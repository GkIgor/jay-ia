package commands

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/GkIgor/jay-ia/internal/chatgpt"
)

type fixtureSession struct {
	chatGPTSession
	loginOptions chatgpt.LoginOptions
}

func (s *fixtureSession) Login(_ context.Context, options chatgpt.LoginOptions, link func(string) error) (chatgpt.AccountInfo, error) {
	s.loginOptions = options
	err := link("http://127.0.0.1:54321/start/synthetic-relay")
	return chatgpt.AccountInfo{ClientID: "oaiapp_jay_fixture", Active: true, PlanEnabled: true}, err
}

func TestChatGPTLoginCommandPublishesLoopbackLink(t *testing.T) {
	var output bytes.Buffer
	session := &fixtureSession{}
	command := chatGPTCommand(func() (*fixtureSession, error) { return session, nil })
	command.SetOut(&output)
	command.SetArgs([]string{"login", "--account", "oaiapp_jay_fixture", "--consent"})
	if err := command.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !session.loginOptions.Consent || session.loginOptions.Account != "oaiapp_jay_fixture" ||
		!strings.Contains(output.String(), "http://127.0.0.1:54321/start/") ||
		!strings.Contains(output.String(), "plan use enabled: true") {
		t.Fatal("CLI did not pass explicit consent and present the loopback connection")
	}
}
