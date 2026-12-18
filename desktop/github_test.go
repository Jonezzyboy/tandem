package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func fakeDeviceFlow(t *testing.T, replies ...string) *atomic.Int32 {
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(body))
		if r.URL.Path != "/login/oauth/access_token" || form.Get("device_code") != "dev" || form.Get("client_id") != "cid" ||
			!strings.HasSuffix(form.Get("grant_type"), ":device_code") {
			t.Errorf("unexpected request %s %s", r.URL.Path, body)
		}
		i := int(n.Add(1)) - 1
		io.WriteString(w, replies[min(i, len(replies)-1)])
	}))
	t.Cleanup(srv.Close)
	oldBase, oldID := githubBase, githubClientID
	githubBase, githubClientID = srv.URL, "cid"
	t.Cleanup(func() { githubBase, githubClientID = oldBase, oldID })
	return &n
}

func TestPollDeviceTokenWaitsForTheUser(t *testing.T) {
	n := fakeDeviceFlow(t, `{"error": "authorization_pending"}`, `{"access_token": "tok"}`)
	token, err := pollDeviceToken(context.Background(), DeviceCode{DeviceCode: "dev", Interval: 1, ExpiresIn: 60})
	if err != nil || token != "tok" || n.Load() != 2 {
		t.Fatalf("token %q, err %v after %d polls", token, err, n.Load())
	}
}

func TestPollDeviceTokenReportsACancelledSignIn(t *testing.T) {
	fakeDeviceFlow(t, `{"error": "access_denied"}`)
	_, err := pollDeviceToken(context.Background(), DeviceCode{DeviceCode: "dev", Interval: 1, ExpiresIn: 60})
	if err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Fatalf("err = %v", err)
	}
}
