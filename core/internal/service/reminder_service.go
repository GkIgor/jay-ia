package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/GkIgor/jay-ia/core/internal/storage"
	"github.com/GkIgor/jay-ia/core/internal/tools"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

const (
	ReminderCreateTool = "reminder.create"
	ReminderListTool   = "reminder.list"
	ReminderCancelTool = "reminder.cancel"

	maxReminderLabel = 240
)

type ReminderService struct {
	repo *storage.ReminderRepository
	now  func() time.Time
}

func NewReminderService(repo *storage.ReminderRepository, now func() time.Time) *ReminderService {
	return &ReminderService{repo: repo, now: now}
}

func (s *ReminderService) RegisterLocalTools(provider *tools.NativeProvider) {
	provider.RegisterTool(tools.NewLocalTool(tools.Definition{
		Name: ReminderCreateTool, Description: "Schedule a one-time local reminder.",
	}, s.create))
	provider.RegisterTool(tools.NewLocalTool(tools.Definition{
		Name: ReminderListTool, Description: "List local reminders and mark those that are due.",
	}, s.list))
	provider.RegisterTool(tools.NewLocalTool(tools.Definition{
		Name: ReminderCancelTool, Description: "Cancel an owned local reminder.",
	}, s.cancel))
}

func (s *ReminderService) create(ctx context.Context, owner string, request ipc.CreateReminderRequest) (ipc.Reminder, error) {
	label := strings.TrimSpace(request.Label)
	if label == "" || !utf8.ValidString(label) || utf8.RuneCountInString(label) > maxReminderLabel || strings.ContainsRune(label, 0) {
		return ipc.Reminder{}, storage.ErrInvalidArgument
	}
	at, err := time.Parse(time.RFC3339, request.ScheduledAt)
	if err != nil {
		return ipc.Reminder{}, storage.ErrInvalidArgument
	}
	scheduled := at.Format(time.RFC3339)
	_, offset := at.Zone()
	zeroOffset := offset == 0 && request.ScheduledAt == strings.TrimSuffix(scheduled, "Z")+"+00:00"
	if offset <= -24*60*60 || offset >= 24*60*60 || (request.ScheduledAt != scheduled && !zeroOffset) {
		return ipc.Reminder{}, storage.ErrInvalidArgument
	}
	id, err := uuid.NewRandom()
	if err != nil {
		return ipc.Reminder{}, err
	}
	reminder, err := s.repo.Create(ctx, owner, id.String(), label, scheduled, at.Unix())
	if err != nil {
		return ipc.Reminder{}, err
	}
	return reminderDTO(reminder, s.now().Unix()), nil
}

func (s *ReminderService) list(ctx context.Context, owner string, request ipc.ListRemindersRequest) (ipc.ListRemindersResponse, error) {
	if request.Limit < 0 || (request.After != "" && !validReminderID(request.After)) {
		return ipc.ListRemindersResponse{}, storage.ErrInvalidArgument
	}
	limit := min(request.Limit, 50)
	if limit == 0 {
		limit = 20
	}
	now := s.now().Unix()
	rows, err := s.repo.List(ctx, owner, request.After, limit+1)
	if err != nil {
		return ipc.ListRemindersResponse{}, err
	}
	response := ipc.ListRemindersResponse{Reminders: make([]ipc.Reminder, 0, min(len(rows), limit))}
	for _, reminder := range rows[:min(len(rows), limit)] {
		response.Reminders = append(response.Reminders, reminderDTO(reminder, now))
	}
	if len(rows) > limit {
		response.Next = rows[limit-1].ID
	}
	return response, nil
}

func (s *ReminderService) cancel(ctx context.Context, owner string, request ipc.CancelReminderRequest) (ipc.Reminder, error) {
	if !validReminderID(request.ID) {
		return ipc.Reminder{}, storage.ErrInvalidArgument
	}
	now := s.now().Unix()
	reminder, err := s.repo.Cancel(ctx, owner, request.ID, now)
	if err != nil {
		return ipc.Reminder{}, err
	}
	return reminderDTO(reminder, now), nil
}

func validReminderID(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed.String() == id
}

func reminderDTO(row storage.Reminder, now int64) ipc.Reminder {
	response := ipc.Reminder{
		ID: row.ID, Label: row.Label, ScheduledAt: row.ScheduledAt, Status: ipc.ReminderPending,
	}
	asOf := now
	if row.CanceledAt != nil {
		asOf = *row.CanceledAt
		response.Status = ipc.ReminderCanceled
		response.CanceledAt = time.Unix(asOf, 0).UTC().Format(time.RFC3339)
	}
	if row.DueEpoch <= asOf {
		response.DueSince = time.Unix(row.DueEpoch, 0).UTC().Format(time.RFC3339)
		if response.Status == ipc.ReminderPending {
			response.Status = ipc.ReminderDue
		}
	}
	return response
}
