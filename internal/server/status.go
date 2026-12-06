package server

import "time"

type statusOutput struct {
	Text      string `json:"text"`
	Timestamp string `json:"timestamp"`
}

func (s *ServerImpl) Status() Response {
	return jsonResponse(200, statusOutput{Text: "ok", Timestamp: time.Now().UTC().Format(time.RFC3339)})
}
