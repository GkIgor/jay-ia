package latency

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"strings"
	"time"

	"github.com/GkIgor/jay-ia/sdk/ipc"
)

const (
	attemptLimit = 32
	attemptTTL   = 2 * time.Minute
	maxQtMS      = 62_000
)

type Phase int

const (
	Save Phase = iota
	Generation
	ReplyPersistence
)

type contextKey int

const (
	connectionKey contextKey = iota
	measurementKey
)

type connection struct {
	registration string
	attempts     map[string]*attempt
}

type attempt struct {
	chat    string
	created time.Time
	row     record
}

type record struct {
	key                        [16]byte
	kind                       string
	saveStatus, generateStatus string
	durations                  [3]*int64
	report                     *ipc.ChatLatencyReport
}

func WithConnection(ctx context.Context) context.Context {
	return context.WithValue(ctx, connectionKey, &connection{})
}

func BindRegistration(ctx context.Context, registration string) {
	if conn, ok := ctx.Value(connectionKey).(*connection); ok {
		if conn.registration != registration {
			conn.registration = registration
			conn.attempts = nil
		}
	}
}

func connectionFor(ctx context.Context, registration string) *connection {
	conn, _ := ctx.Value(connectionKey).(*connection)
	if conn == nil || conn.registration == "" || conn.registration != registration {
		return nil
	}
	return conn
}

func (j *Journal) Observe(ctx context.Context, req *ipc.RequestEnvelope) (context.Context, func(bool)) {
	if j == nil {
		return ctx, func(bool) {}
	}

	save := req.Type == ipc.MsgCreateMessage
	sample := &attempt{created: time.Now()}
	sample.row.kind = "process"
	if save {
		sample.row.kind = "save"
	}
	if conn := connectionFor(ctx, req.ClientID); conn != nil {
		sample = conn.correlate(req, sample, save)
	}
	if sample.row.key == [16]byte{} {
		_, _ = rand.Read(sample.row.key[:])
	}

	return context.WithValue(ctx, measurementKey, &sample.row.durations), func(success bool) {
		status := "failed"
		switch {
		case success:
			status = "ok"
		case ctx.Err() != nil:
			status = "canceled"
		}
		if save {
			sample.row.saveStatus = status
		} else {
			sample.row.generateStatus = status
		}
		j.enqueue(sample.row)
	}
}

func (c *connection) correlate(req *ipc.RequestEnvelope, sample *attempt, save bool) *attempt {
	var tag ipc.ChatLatencyTag
	if !decode(req.ChatLatency, &tag, 96) || !validToken(tag.Token) || (save && tag.Retry) {
		return sample
	}
	var payload struct {
		ChatID string `json:"chat_id"`
	}
	if json.Unmarshal(req.Payload, &payload) != nil {
		return sample
	}
	sample.chat = strings.TrimSpace(payload.ChatID)
	if len(sample.chat) == 0 || len(sample.chat) > 128 {
		return sample
	}

	c.expire(sample.created)
	if existing := c.attempts[tag.Token]; existing != nil {
		if !save && !tag.Retry && existing.chat == sample.chat &&
			existing.row.saveStatus == "ok" && existing.row.generateStatus == "" {
			return existing
		}
		return sample
	}
	if len(c.attempts) >= attemptLimit || (!save && !tag.Retry) {
		return sample
	}

	if c.attempts == nil {
		c.attempts = make(map[string]*attempt)
	}
	sample.row.kind = "send"
	if tag.Retry {
		sample.row.kind = "retry"
	}
	c.attempts[tag.Token] = sample
	return sample
}

func (c *connection) expire(now time.Time) {
	for token, sample := range c.attempts {
		if now.Sub(sample.created) >= attemptTTL {
			delete(c.attempts, token)
		}
	}
}

func Measure(ctx context.Context, phase Phase) func() {
	values, _ := ctx.Value(measurementKey).(*[3]*int64)
	if values == nil {
		return func() {}
	}
	start := time.Now()
	return func() {
		if values[phase] == nil {
			elapsed := time.Since(start).Microseconds()
			values[phase] = &elapsed
		}
	}
}

func (j *Journal) Report(ctx context.Context, registration string, raw json.RawMessage) ipc.ErrorCode {
	if j == nil {
		return ipc.ErrNotImplemented
	}
	var report ipc.ChatLatencyReport
	if !decode(raw, &report, 384) || !validToken(report.Token) || !validReport(report) {
		return ipc.ErrInvalidFormat
	}

	conn := connectionFor(ctx, registration)
	if conn == nil {
		return ipc.ErrForbidden
	}
	conn.expire(time.Now())
	sample := conn.attempts[report.Token]
	if sample == nil {
		return ipc.ErrNotFound
	}
	if sample.row.report != nil {
		return ipc.ErrConflict
	}
	if report.Outcome == "visible" {
		if sample.row.generateStatus != "ok" ||
			(sample.row.kind == "send") != (report.SaveRPCMS != nil) {
			return ipc.ErrInvalidFormat
		}
	}

	report.Token = ""
	sample.row.report = &report
	j.enqueue(sample.row)
	return ipc.ErrSuccess
}

func validReport(r ipc.ChatLatencyReport) bool {
	if !bounded(r.ElapsedMS) {
		return false
	}
	switch r.Outcome {
	case "visible":
		if !bounded(r.GenerationRPCMS) || !bounded(r.UIFrameMS) ||
			(r.SaveRPCMS != nil && !bounded(r.SaveRPCMS)) {
			return false
		}
		parts := *r.GenerationRPCMS + *r.UIFrameMS
		if r.SaveRPCMS != nil {
			parts += *r.SaveRPCMS
		}
		return parts <= *r.ElapsedMS
	case "not_visible", "save_failed", "generation_failed", "disconnected",
		"no_frame", "timeout", "superseded", "canceled":
		return r.SaveRPCMS == nil && r.GenerationRPCMS == nil && r.UIFrameMS == nil
	default:
		return false
	}
}

func bounded(n *int) bool {
	return n != nil && *n >= 0 && *n <= maxQtMS
}

func validToken(s string) bool {
	return len(s) == 32 && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f')
	}) == -1
}

func decode(raw json.RawMessage, value any, limit int) bool {
	if len(raw) == 0 || len(raw) > limit || raw[0] != '{' {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value) == nil && decoder.Decode(new(any)) == io.EOF
}
