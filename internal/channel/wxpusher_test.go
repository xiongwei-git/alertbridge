package channel

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/xiongwei-git/alertbridge/internal/domain"
)

type wxPusherTransport func(*http.Request) (*http.Response, error)

func (f wxPusherTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestWxPusherSend(t *testing.T) {
	for _, tc := range []struct {
		name        string
		status      int
		body        string
		fail, retry bool
	}{
		{"accepted", 200, `{"code":1000,"data":[{"code":1000},{"code":1000}]}`, false, false},
		{"partial rejection", 200, `{"code":1000,"data":[{"code":1000},{"code":1001}]}`, true, false},
		{"rejected", 200, `{"code":1001,"data":null}`, true, false},
		{"empty results", 200, `{"code":1000,"data":[]}`, true, false},
		{"invalid response", 200, `broken`, true, false},
		{"rate limited", 429, "", true, true},
		{"server error", 503, "", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: wxPusherTransport(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodPost || req.URL.String() != "https://wxpusher.zjiecode.com/api/send/message" || req.Header.Get("Content-Type") != "application/json" {
					t.Fatal("unexpected request")
				}
				var payload struct {
					AppToken, Content, Summary string
					ContentType                int
					UIDs                       []string
					TopicIDs                   []int64
				}
				if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
					t.Fatal(err)
				}
				if payload.AppToken != "AT_mock" || payload.ContentType != 1 || !strings.Contains(payload.Content, "正文") || len([]rune(payload.Summary)) != 100 ||
					!reflect.DeepEqual(payload.UIDs, []string{"UID_mock"}) || !reflect.DeepEqual(payload.TopicIDs, []int64{123}) {
					t.Fatal("unexpected WxPusher payload")
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			sender := NewWxPusherSender(WxPusherConfig{AppToken: "AT_mock", Client: client, UIDs: []string{"UID_mock"}, TopicIDs: []int64{123}})
			status, err := sender.Send(context.Background(), domain.Event{Title: strings.Repeat("告", 101), Message: "正文"})
			if status != tc.status || (err != nil) != tc.fail {
				t.Fatalf("got status %d, err %v", status, err)
			}
			var sendErr *SendError
			if tc.fail && (!errors.As(err, &sendErr) || sendErr.Retryable != tc.retry) {
				t.Fatalf("unexpected retry behavior: %#v", err)
			}
		})
	}
}
