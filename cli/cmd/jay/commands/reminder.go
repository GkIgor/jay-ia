package commands

import (
	"github.com/GkIgor/jay-ia/sdk/ipc"
	"github.com/spf13/cobra"
)

func newReminderCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "reminder", Short: "Manage one-time local reminders"}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "create RFC3339 LABEL",
			Short: "Create a reminder with an explicit UTC offset",
			Args:  cobra.ExactArgs(2),
			RunE: func(cmd *cobra.Command, args []string) error {
				return printLocalRPC(cmd, ipc.MsgCreateReminder, ipc.CreateReminderRequest{
					ScheduledAt: args[0], Label: args[1],
				})
			},
		},
		newReminderListCmd(),
		&cobra.Command{
			Use:   "cancel ID",
			Short: "Cancel a local reminder",
			Args:  cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return printLocalRPC(cmd, ipc.MsgCancelReminder, ipc.CancelReminderRequest{ID: args[0]})
			},
		},
	)
	return cmd
}

func newReminderListCmd() *cobra.Command {
	var request ipc.ListRemindersRequest
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List local reminders and show which are due",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return printLocalRPC(cmd, ipc.MsgListReminders, request)
		},
	}
	cmd.Flags().StringVar(&request.After, "after", "", "Cursor from the previous page")
	cmd.Flags().IntVar(&request.Limit, "limit", 0, "Maximum number of reminders (up to 50)")
	return cmd
}
