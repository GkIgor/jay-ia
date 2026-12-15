package api

import (
	"github.com/GkIgor/jay-ia/core/internal/service"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

func RegisterReminderRoutes(router *Router, registrations *service.RegistrationService, reminders *service.ReminderService) {
	registerOwnerOperation(router, registrations, ipc.MsgCreateReminder, reminders.Create)
	registerOwnerOperation(router, registrations, ipc.MsgListReminders, reminders.List)
	registerOwnerOperation(router, registrations, ipc.MsgCancelReminder, reminders.Cancel)
}
