package commands

import (
	"fmt"
	"io"

	"github.com/GkIgor/jay-ia/sdk/ipc"
	"github.com/spf13/cobra"
)

func newMemoryCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "memory", Short: "Search, read, and save local memory"}
	cmd.AddCommand(newMemorySearchCmd(), newMemoryReadCmd(), newMemorySaveCmd())
	return cmd
}

func newMemorySearchCmd() *cobra.Command {
	var request ipc.SearchChatMemoryRequest
	cmd := &cobra.Command{
		Use:   "search CHAT_ID",
		Short: "Search the local memory index in an owned chat",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			request.ChatID = args[0]
			return printLocalRPC(cmd, ipc.MsgSearchChatMemory, request)
		},
	}
	cmd.Flags().StringVar(&request.Topic, "topic", "", "Match an exact topic")
	cmd.Flags().StringVar(&request.Query, "query", "", "Match text in the index")
	cmd.Flags().StringVar(&request.From, "from", "", "Start of the search period in RFC 3339")
	cmd.Flags().StringVar(&request.To, "to", "", "End of the search period in RFC 3339")
	cmd.Flags().IntVar(&request.Limit, "limit", 0, "Maximum number of results (up to 10)")
	cmd.Flags().StringVar(&request.Before, "before", "", "Cursor from the previous page")
	return cmd
}

func newMemoryReadCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "read CHAT_ID REFERENCE",
		Short: "Read one approved memory excerpt",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return printLocalRPC(cmd, ipc.MsgReadChatMemory, ipc.ReadChatMemoryRequest{ChatID: args[0], Reference: args[1]})
		},
	}
}

func newMemorySaveCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "save CATEGORY TOPIC",
		Short: "Save an explicit memory note from standard input",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			const maxNoteBytes = 4 * 4000
			text, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), maxNoteBytes+1))
			if err != nil {
				return err
			}
			if len(text) > maxNoteBytes {
				return fmt.Errorf("memory note exceeds 4000 characters")
			}
			return printLocalRPC(cmd, ipc.MsgSaveMemory, ipc.SaveMemoryRequest{Category: args[0], Topic: args[1], Text: string(text)})
		},
	}
}

func printLocalRPC(cmd *cobra.Command, kind ipc.MessageType, input any) error {
	response, err := sendRPC(kind, globalClientID, input)
	if err != nil {
		return err
	}
	if response.Status != ipc.ErrSuccess {
		return fmt.Errorf("%s: %s", cmd.CommandPath(), getErrorMessage(response))
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), string(response.Payload))
	return err
}
