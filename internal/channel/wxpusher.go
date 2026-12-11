package channel

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/xiongwei-git/alertbridge/internal/domain"
)

const wxPusherEndpoint = "https://wxpusher.zjiecode.com/api/send/message"

type WxPusherConfig struct {
	AppToken string
	UIDs     []string
	TopicIDs []int64
	Client   *http.Client
}

type WxPusherSender struct{ cfg WxPusherConfig }

func NewWxPusherSender(cfg WxPusherConfig) *WxPusherSender {
	if cfg.Client == nil {
		cfg.Client = SecureHTTPClient(8 * time.Second)
	}
	return &WxPusherSender{cfg: cfg}
}

func (s *WxPusherSender) Send(ctx context.Context, event domain.Event) (int, error) {
	summary := []rune(event.Title)
	if len(summary) > 100 {
		summary = summary[:100]
	}
	payload := struct {
		AppToken    string   `json:"appToken"`
		Content     string   `json:"content"`
		Summary     string   `json:"summary,omitempty"`
		ContentType int      `json:"contentType"`
		UIDs        []string `json:"uids,omitempty"`
		TopicIDs    []int64  `json:"topicIds,omitempty"`
	}{s.cfg.AppToken, renderPlainText(event), string(summary), 1, s.cfg.UIDs, s.cfg.TopicIDs}
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, &SendError{Message: "encode WxPusher payload"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, wxPusherEndpoint, bytes.NewReader(body))
	if err != nil {
		return 0, &SendError{Message: "create WxPusher request"}
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := s.cfg.Client.Do(req)
	if err != nil {
		return 0, &SendError{Message: "WxPusher request failed", Retryable: true}
	}
	defer response.Body.Close()

	status := response.StatusCode
	if status < 200 || status >= 300 {
		return status, &SendError{Message: "WxPusher returned an HTTP error", StatusCode: status, Retryable: retryableHTTP(status)}
	}
	var result struct {
		Code int `json:"code"`
		Data []struct {
			Code int `json:"code"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&result); err != nil {
		return status, &SendError{Message: "invalid WxPusher response", StatusCode: status}
	}
	if result.Code != 1000 || len(result.Data) == 0 {
		return status, &SendError{Message: "WxPusher rejected the notification", StatusCode: status}
	}
	for _, target := range result.Data {
		if target.Code != 1000 {
			return status, &SendError{Message: "WxPusher rejected one or more recipients", StatusCode: status}
		}
	}
	return status, nil
}
