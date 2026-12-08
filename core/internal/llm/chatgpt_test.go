package llm

import (
	"strings"
	"testing"
)

func TestChatGPTStreamRequiresCompletion(t *testing.T) {
	for _, stream := range []string{
		"{\"type\":\"response.completed\"}\n",
		"data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\n",
		"data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\ndata: {\"type\":\"response.failed\"}\n\n",
		"data: {\"type\":\"response.incomplete\"}\n\n",
		"data: {\"type\":\"response.completed\"}\n\n",
	} {
		if result, err := readChatGPTStream(t.Context(), strings.NewReader(stream), false); err == nil || result != nil {
			t.Fatal("an incomplete or empty stream returned a successful response")
		}
	}
}
