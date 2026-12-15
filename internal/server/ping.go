package server

import "time"

type pingOutput struct {
	Text      string `json:"text"`
	Timestamp string `json:"timestamp"`
}

func (s *ServerImpl) Ping() Response {
	return jsonResponse(200, pingOutput{Text: "ok", Timestamp: time.Now().UTC().Format(time.RFC3339)})
}
