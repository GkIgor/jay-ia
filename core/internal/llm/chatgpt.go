package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"strings"

	"github.com/GkIgor/jay-ia/core/internal/tools"
)

const (
	chatGPTResponses    = "https://api.openai.com/v1/responses"
	DefaultChatGPTModel = "gpt-6.2-sol"
)

type ChatGPTClient struct {
	model       string
	accessToken func(context.Context) (string, error)
	http        *http.Client
	fixture     bool
}

func NewChatGPTClient(model string, token func(context.Context) (string, error), transport http.RoundTripper) *ChatGPTClient {
	if model == "" {
		model = DefaultChatGPTModel
	}
	return &ChatGPTClient{model: model, accessToken: token, http: &http.Client{
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

type responseInput struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (c *ChatGPTClient) GenerateContent(ctx context.Context, history []Message, definitions []tools.Definition) (*Response, error) {
	payload, err := c.responsePayload(history, definitions)
	if err != nil {
		return nil, err
	}

	token, err := c.accessToken(ctx)
	if err != nil {
		return nil, err
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, chatGPTResponses, bytes.NewReader(payload))
	if err != nil {
		return nil, errors.New("cannot construct ChatGPT Responses request")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "text/event-stream")
	request.Header.Set("Authorization", "Bearer "+token)

	response, err := c.http.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("ChatGPT Responses transport failed")
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, responseHTTPError(response)
	}

	mediaType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	missingMediaType := len(response.Header.Values("Content-Type")) == 0
	if mediaType != "text/event-stream" && !missingMediaType {
		return nil, unexpectedChatGPTMediaType(response, mediaType)
	}

	result, err := readChatGPTStream(ctx, response.Body, c.fixture)
	if err != nil && missingMediaType {
		return nil, fmt.Errorf("%w: %v", unexpectedChatGPTMediaType(response, ""), err)
	}
	if err == nil && (c.fixture || missingMediaType) {
		if missingMediaType {
			mediaType = "absent"
		}
		log.Printf("ChatGPT Responses: completed SSE, HTTP %d, media type %s, function calls %d%s",
			response.StatusCode, mediaType, len(result.FunctionCalls), chatGPTRequestID(response))
	}
	return result, err
}

func unexpectedChatGPTMediaType(response *http.Response, mediaType string) error {
	switch mediaType {
	case "application/json", "application/octet-stream", "text/html", "text/plain":
	case "":
		mediaType = "missing or invalid"
	default:
		mediaType = "unrecognized"
	}
	return fmt.Errorf("ChatGPT Responses stream expected (HTTP %d, media type %s, content length %d%s)",
		response.StatusCode, mediaType, response.ContentLength, chatGPTRequestID(response))
}

func responseHTTPError(response *http.Response) error {
	var payload struct {
		Error struct{ Code string }
	}
	_ = json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&payload)

	message := fmt.Sprintf("ChatGPT Responses returned HTTP %d", response.StatusCode)
	switch payload.Error.Code {
	case "subscription_sharing_user_not_eligible", "subscription_sharing_usage_limit_exceeded",
		"subscription_sharing_usage_unavailable", "subscription_sharing_unsupported_capability",
		"subscription_sharing_route_not_supported", "subscription_sharing_invalid_user",
		"subscription_sharing_user_unavailable", "chatpass_v2_scope_not_authorized",
		"chatpass_v2_invalid_authorization_context":
		message += " (" + payload.Error.Code + ")"
	}
	return errors.New(message + chatGPTRequestID(response))
}

func chatGPTRequestID(response *http.Response) string {
	id := response.Header.Get("X-Request-Id")
	if strings.HasPrefix(id, "req_") && len(id) <= 96 && strings.IndexFunc(id, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-')
	}) == -1 {
		return ", request " + id
	}
	return ""
}

func readChatGPTStream(ctx context.Context, body io.Reader, fixture bool) (*Response, error) {
	const maxEvent = 2 << 20
	eventLimit, textLimit := maxEvent, 8<<20
	if fixture {
		body = io.LimitReader(body, 512<<10)
		eventLimit, textLimit = maxFixtureReplayBytes*2, 8<<10
	}

	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 16<<10), eventLimit)
	var text, data strings.Builder

	for scanner.Scan() {
		line := scanner.Text()
		if value, ok := strings.CutPrefix(line, "data:"); ok {
			if data.Len()+len(value)+1 > eventLimit {
				return nil, errors.New("ChatGPT event exceeded the response limit")
			}
			data.WriteString(strings.TrimPrefix(value, " "))
			data.WriteByte('\n')
			continue
		}

		if line != "" {
			if !strings.HasPrefix(line, ":") && !strings.HasPrefix(line, "event:") &&
				!strings.HasPrefix(line, "id:") && !strings.HasPrefix(line, "retry:") {
				return nil, errors.New("invalid ChatGPT Responses event framing")
			}
			continue
		}
		if data.Len() == 0 {
			continue
		}

		var event struct {
			Type, Delta string
			Response    struct {
				Output []json.RawMessage
			}
		}
		if json.Unmarshal([]byte(data.String()), &event) != nil {
			return nil, errors.New("invalid ChatGPT Responses stream event")
		}
		data.Reset()

		switch event.Type {
		case "response.output_text.delta":
			if text.Len()+len(event.Delta) > textLimit {
				return nil, errors.New("ChatGPT text exceeded the response limit")
			}
			text.WriteString(event.Delta)
		case "response.completed":
			calls, err := completedFixtureCalls(event.Response.Output, fixture)
			if err != nil {
				return nil, err
			}
			if len(calls) != 0 {
				return &Response{Text: text.String(), FunctionCalls: calls}, nil
			}
			if strings.TrimSpace(text.String()) == "" {
				return nil, errors.New("ChatGPT completed without usable text")
			}
			return &Response{Text: text.String()}, nil
		case "response.failed", "response.incomplete", "error":
			return nil, fmt.Errorf("ChatGPT Responses stream ended with %s", event.Type)
		}
	}

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if scanner.Err() != nil {
		return nil, errors.New("ChatGPT Responses stream could not be read")
	}
	return nil, errors.New("ChatGPT Responses stream ended before response.completed")
}
