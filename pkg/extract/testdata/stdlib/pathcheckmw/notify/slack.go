package notify

import (
	"bytes"
	"encoding/json"
)

type slackPayload struct {
	Text string `json:"text"`
}

func Slack(text string) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	return enc.Encode(slackPayload{Text: text})
}
