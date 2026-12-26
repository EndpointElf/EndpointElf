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
	return json.NewEncoder(&buf).Encode(slackPayload{Text: text})
}
