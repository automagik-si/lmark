package main

import "testing"

func TestAnsweringModelUsesCompleteProtocolEnvelope(t *testing.T) {
	nested := `{"object":"chat.completion","choices":[{"message":{"model":"in-content"}}]}`
	envelope := `{"object":"chat.completion.chunk","model":"example/real","choices":[{"delta":{"model":"in-content"}}]}`
	for _, tc := range []struct {
		input string
		size  int64
		want  string
	}{
		{nested, int64(len(nested)), ""},
		{envelope, int64(len(envelope)), "example/real"},
		{"data: " + envelope + "\n\n", 1 << 20, "example/real"},
		{"data: " + envelope + "\n", 1 << 20, ""},
	} {
		if got := answeringModel([]byte(tc.input), tc.size); got != tc.want {
			t.Errorf("answering model %q, want %q", got, tc.want)
		}
	}
}
