package ipc

type ReminderStatus string

const (
	ReminderPending  ReminderStatus = "pending"
	ReminderDue      ReminderStatus = "due"
	ReminderCanceled ReminderStatus = "canceled"
)

type Reminder struct {
	ID          string         `json:"id"`
	Label       string         `json:"label"`
	ScheduledAt string         `json:"scheduled_at"`
	Status      ReminderStatus `json:"status"`
	DueSince    string         `json:"due_since,omitempty"`
	CanceledAt  string         `json:"canceled_at,omitempty"`
}

type CreateReminderRequest struct {
	Label       string `json:"label"`
	ScheduledAt string `json:"scheduled_at"`
}

type ListRemindersRequest struct {
	After string `json:"after,omitempty"`
	Limit int    `json:"limit,omitempty"`
}

type ListRemindersResponse struct {
	Reminders []Reminder `json:"reminders"`
	Next      string     `json:"next,omitempty"`
}

type CancelReminderRequest struct {
	ID string `json:"id"`
}
