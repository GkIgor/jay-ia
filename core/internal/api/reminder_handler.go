package api

import (
	"github.com/GkIgor/jay-ia/core/internal/service"
	"github.com/GkIgor/jay-ia/core/internal/tools"
	"github.com/GkIgor/jay-ia/sdk/ipc"
)

func RegisterReminderRoutes(router *Router, registrations *service.RegistrationService, localTools *tools.ToolBus) {
	registerLocalTool[ipc.CreateReminderRequest](router, registrations, localTools, ipc.MsgCreateReminder, service.ReminderCreateTool)
	registerLocalTool[ipc.ListRemindersRequest](router, registrations, localTools, ipc.MsgListReminders, service.ReminderListTool)
	registerLocalTool[ipc.CancelReminderRequest](router, registrations, localTools, ipc.MsgCancelReminder, service.ReminderCancelTool)
}
