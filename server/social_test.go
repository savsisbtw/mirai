package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func postJSON(handler http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestAccountInviteAndChat(t *testing.T) {
	app := newApp(t.TempDir())
	handler := app.routes()
	host := postJSON(handler, "POST", "/v1/account", "", `{"username":"primer","nick":"Прима"}`)
	if host.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", host.Code, host.Body.String())
	}
	var hostUser socUser
	if json.Unmarshal(host.Body.Bytes(), &hostUser) != nil || hostUser.Token == "" || hostUser.Username != "primer" {
		t.Fatalf("user: %s", host.Body.String())
	}
	again := postJSON(handler, "POST", "/v1/account", "", `{"username":"Primer","nick":"другой"}`)
	if again.Code != http.StatusConflict {
		t.Fatalf("duplicate: %d", again.Code)
	}
	guest := postJSON(handler, "POST", "/v1/account", "", `{"username":"guest","nick":"Гость"}`)
	var guestUser socUser
	json.Unmarshal(guest.Body.Bytes(), &guestUser)

	self := postJSON(handler, "POST", "/v1/rooms", hostUser.Token, `{"username":"primer"}`)
	if self.Code != http.StatusBadRequest {
		t.Fatalf("self: %d", self.Code)
	}
	missing := postJSON(handler, "POST", "/v1/rooms", hostUser.Token, `{"username":"nobody"}`)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing: %d", missing.Code)
	}
	created := postJSON(handler, "POST", "/v1/rooms", hostUser.Token, `{"username":"@guest","titleName":"Серия"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("invite: %d %s", created.Code, created.Body.String())
	}
	var createdBody struct {
		Room    socRoom `json:"room"`
		RetryAt int64   `json:"retryAt"`
	}
	json.Unmarshal(created.Body.Bytes(), &createdBody)
	if createdBody.Room.ID == "" || createdBody.RetryAt < time.Now().UnixMilli() {
		t.Fatalf("room: %+v", createdBody)
	}
	cooled := postJSON(handler, "POST", "/v1/rooms", hostUser.Token, `{"username":"guest"}`)
	if cooled.Code != http.StatusTooManyRequests {
		t.Fatalf("cooldown: %d %s", cooled.Code, cooled.Body.String())
	}

	inbox := postJSON(handler, "GET", "/v1/invites", guestUser.Token, "")
	var invites []inviteView
	json.Unmarshal(inbox.Body.Bytes(), &invites)
	if len(invites) != 1 || invites[0].FromUser != "primer" || invites[0].FromNick != "Прима" {
		t.Fatalf("inbox: %s", inbox.Body.String())
	}
	accepted := postJSON(handler, "POST", "/v1/invites/"+invites[0].ID+"/accept", guestUser.Token, "")
	if accepted.Code != http.StatusOK {
		t.Fatalf("accept: %d", accepted.Code)
	}
	sent := postJSON(handler, "POST", "/v1/rooms/"+createdBody.Room.ID+"/messages", guestUser.Token, `{"text":"я тут"}`)
	if sent.Code != http.StatusCreated {
		t.Fatalf("message: %d %s", sent.Code, sent.Body.String())
	}
	listed := postJSON(handler, "GET", "/v1/rooms/"+createdBody.Room.ID+"/messages", hostUser.Token, "")
	if !strings.Contains(listed.Body.String(), "я тут") {
		t.Fatalf("list: %s", listed.Body.String())
	}

	mark := postJSON(handler, "PUT", "/v1/me/marks", guestUser.Token, `{"titleId":"s1","name":"Тест","status":"done"}`)
	if mark.Code != http.StatusOK {
		t.Fatalf("mark: %d", mark.Code)
	}
	profile := postJSON(handler, "GET", "/v1/users/guest", "", "")
	if !strings.Contains(profile.Body.String(), `"status":"done"`) || strings.Contains(profile.Body.String(), guestUser.Token) {
		t.Fatalf("profile: %s", profile.Body.String())
	}
}

func TestFaceSniff(t *testing.T) {
	gif := append([]byte("GIF89a"), bytes.Repeat([]byte{0}, 16)...)
	kindType, kind, ok := sniffFace(gif)
	if !ok || kindType != "image/gif" || kind != "image" {
		t.Fatalf("%s %s %v", kindType, kind, ok)
	}
	if _, _, ok := sniffFace([]byte("nope")); ok {
		t.Fatal("junk accepted")
	}
}
