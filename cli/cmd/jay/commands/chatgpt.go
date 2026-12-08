package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/GkIgor/jay-ia/internal/chatgpt"
	"github.com/spf13/cobra"
)

func newChatGPTCmd() *cobra.Command {
	return chatGPTCommand(chatgpt.NewManager)
}

type chatGPTSession interface {
	Login(context.Context, chatgpt.LoginOptions, func(string) error) (chatgpt.AccountInfo, error)
	Accounts(context.Context) ([]chatgpt.AccountInfo, error)
	Select(context.Context, string) error
	Logout(context.Context, string) error
}

func chatGPTCommand[M chatGPTSession](manager func() (M, error)) *cobra.Command {
	command := &cobra.Command{Use: "chatgpt", Short: "Manage Jay's Sign in with ChatGPT connection"}
	var options chatgpt.LoginOptions
	login := &cobra.Command{Use: "login", Short: "Continue with ChatGPT", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		if options.New && options.Account != "" {
			return errors.New("choose either --new or --account")
		}
		m, err := manager()
		if err != nil {
			return err
		}
		signalCtx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		ctx, cancel := context.WithTimeout(signalCtx, 5*time.Minute)
		defer cancel()
		info, err := m.Login(ctx, options, func(link string) error {
			_, err := fmt.Fprintf(cmd.OutOrStdout(),
				"Continue with ChatGPT in your browser: %s\nIf you enable the chatgpt provider, Jay sends the selected chat context to OpenAI under this account's plan.\n",
				link)
			return err
		})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "Active ChatGPT registration: %s (plan use enabled: %t)\n", info.ClientID, info.PlanEnabled)
		return err
	}}
	login.Flags().BoolVar(&options.New, "new", false, "Register a different account or workspace")
	login.Flags().StringVar(&options.Account, "account", "", "Sign in again to a saved registration")
	login.Flags().BoolVar(&options.Consent, "consent", false, "Explicitly request consent for plan use again")

	status := &cobra.Command{Use: "status", Short: "List local ChatGPT registrations and the active account", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		m, err := manager()
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), 5*time.Second)
		defer cancel()
		accounts, err := m.Accounts(ctx)
		if err != nil {
			return err
		}
		if len(accounts) == 0 {
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "No Jay ChatGPT registrations. Run jay chatgpt login to connect one.")
			return err
		}
		for _, info := range accounts {
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s email=%q active=%t signed_in=%t plan_use=%t\n",
				info.ClientID, info.Email, info.Active, info.SignedIn, info.PlanEnabled); err != nil {
				return err
			}
		}
		return nil
	}}
	use := &cobra.Command{Use: "use CLIENT_ID", Short: "Select the active ChatGPT registration", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		m, err := manager()
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), 5*time.Second)
		defer cancel()
		return m.Select(ctx, args[0])
	}}
	logout := &cobra.Command{Use: "logout [CLIENT_ID]", Short: "Revoke and clear a ChatGPT session", Args: cobra.MaximumNArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		m, err := manager()
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), 45*time.Second)
		defer cancel()
		var id string
		if len(args) != 0 {
			id = args[0]
		}
		if err := m.Logout(ctx, id); err != nil {
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), "Signed out of ChatGPT.")
		return err
	}}
	command.AddCommand(login, status, use, logout)
	return command
}
