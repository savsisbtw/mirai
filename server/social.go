package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const inviteGap = 30 * time.Second

type socUser struct {
	ID         string `json:"id"`
	Username   string `json:"username"`
	Nick       string `json:"nick"`
	Avatar     string `json:"avatar,omitempty"`
	AvatarKind string `json:"avatarKind,omitempty"`
	Banner     string `json:"banner,omitempty"`
	BannerKind string `json:"bannerKind,omitempty"`
	DND        bool   `json:"dnd"`
	Token      string `json:"token,omitempty"`
	InviteAt   int64  `json:"inviteAt,omitempty"`
}

type socMark struct {
	User    string `json:"user"`
	TitleID string `json:"titleId"`
	Name    string `json:"name"`
	Poster  string `json:"poster,omitempty"`
	Status  string `json:"status"`
	At      int64  `json:"at"`
}

type socRoom struct {
	ID        string `json:"id"`
	Host      string `json:"host"`
	TitleName string `json:"titleName,omitempty"`
	TitleID   string `json:"titleId,omitempty"`
	Created   int64  `json:"created"`
}

type socInvite struct {
	ID    string `json:"id"`
	Room  string `json:"room"`
	From  string `json:"from"`
	To    string `json:"to"`
	State string `json:"state"`
	At    int64  `json:"at"`
}

type socMessage struct {
	ID   string `json:"id"`
	Room string `json:"room"`
	User string `json:"user"`
	Text string `json:"text"`
	At   int64  `json:"at"`
}

type faceMeta struct {
	Type string `json:"type"`
	Kind string `json:"kind"`
}

type socialDB struct {
	mu       sync.Mutex
	dir      string
	Users    []socUser           `json:"users"`
	Marks    []socMark           `json:"marks"`
	Rooms    []socRoom           `json:"rooms"`
	Invites  []socInvite         `json:"invites"`
	Messages []socMessage        `json:"messages"`
	Faces    map[string]faceMeta `json:"faces"`
}

func openSocial(dir string) *socialDB {
	db := &socialDB{dir: dir, Faces: map[string]faceMeta{}}
	data, err := os.ReadFile(filepath.Join(dir, "social.json"))
	if err == nil {
		_ = json.Unmarshal(data, db)
	}
	if db.Faces == nil {
		db.Faces = map[string]faceMeta{}
	}
	return db
}

func (db *socialDB) saveLocked() {
	raw, err := json.Marshal(db)
	if err != nil {
		return
	}
	path := filepath.Join(db.dir, "social.json")
	tmp := path + ".tmp"
	if os.WriteFile(tmp, raw, 0o644) == nil {
		_ = os.Rename(tmp, path)
	}
}

func randomID(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func cleanUsername(raw string) (string, bool) {
	raw = strings.TrimSpace(strings.TrimPrefix(raw, "@"))
	raw = strings.ToLower(raw)
	if len(raw) < 3 || len(raw) > 20 {
		return "", false
	}
	for _, r := range raw {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' {
			return "", false
		}
	}
	return raw, true
}

func cleanNick(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || utf8.RuneCountInString(raw) > 32 {
		return "", false
	}
	for _, r := range raw {
		if r < 32 || r == 127 {
			return "", false
		}
	}
	return raw, true
}

func validStatus(status string) bool {
	switch status {
	case "plan", "watching", "done", "":
		return true
	default:
		return false
	}
}

func (db *socialDB) userByName(name string) *socUser {
	for i := range db.Users {
		if db.Users[i].Username == name {
			return &db.Users[i]
		}
	}
	return nil
}

func (db *socialDB) userByToken(token string) *socUser {
	if token == "" {
		return nil
	}
	for i := range db.Users {
		if db.Users[i].Token == token {
			return &db.Users[i]
		}
	}
	return nil
}

func (db *socialDB) userByID(id string) *socUser {
	for i := range db.Users {
		if db.Users[i].ID == id {
			return &db.Users[i]
		}
	}
	return nil
}

func bearer(r *http.Request) string {
	value := r.Header.Get("Authorization")
	token, ok := strings.CutPrefix(value, "Bearer ")
	if !ok {
		return ""
	}
	return strings.TrimSpace(token)
}

func (a *App) viewer(r *http.Request) (socUser, bool) {
	a.social.mu.Lock()
	defer a.social.mu.Unlock()
	user := a.social.userByToken(bearer(r))
	if user == nil {
		return socUser{}, false
	}
	return *user, true
}

func publicUser(user socUser) socUser {
	user.Token = ""
	user.InviteAt = 0
	user.DND = false
	return user
}

func (a *App) handleAccount(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Nick     string `json:"nick"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body) != nil {
		writeError(w, r, http.StatusBadRequest, "плохой запрос")
		return
	}
	username, ok := cleanUsername(body.Username)
	if !ok {
		writeError(w, r, http.StatusBadRequest, "юзернейм: 3–20 символов, латиница, цифры и _")
		return
	}
	nick, ok := cleanNick(body.Nick)
	if !ok {
		writeError(w, r, http.StatusBadRequest, "ник от 1 до 32 символов")
		return
	}
	a.social.mu.Lock()
	defer a.social.mu.Unlock()
	if a.social.userByName(username) != nil {
		writeError(w, r, http.StatusConflict, "этот @username уже занят")
		return
	}
	user := socUser{
		ID:       randomID(8),
		Username: username,
		Nick:     nick,
		Token:    randomID(24),
	}
	a.social.Users = append(a.social.Users, user)
	a.social.saveLocked()
	writeJSON(w, r, http.StatusCreated, user)
}

func (a *App) handleMe(w http.ResponseWriter, r *http.Request) {
	a.social.mu.Lock()
	defer a.social.mu.Unlock()
	user := a.social.userByToken(bearer(r))
	if user == nil {
		writeError(w, r, http.StatusUnauthorized, "нет аккаунта")
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, r, http.StatusOK, *user)
		return
	}
	var body struct {
		Nick *string `json:"nick"`
		DND  *bool   `json:"dnd"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body) != nil {
		writeError(w, r, http.StatusBadRequest, "плохой запрос")
		return
	}
	if body.Nick != nil {
		nick, ok := cleanNick(*body.Nick)
		if !ok {
			writeError(w, r, http.StatusBadRequest, "ник от 1 до 32 символов")
			return
		}
		user.Nick = nick
	}
	if body.DND != nil {
		user.DND = *body.DND
	}
	a.social.saveLocked()
	writeJSON(w, r, http.StatusOK, *user)
}

func sniffFace(data []byte) (string, string, bool) {
	if len(data) >= 6 && bytes.HasPrefix(data, []byte("GIF87a")) || len(data) >= 6 && bytes.HasPrefix(data, []byte("GIF89a")) {
		return "image/gif", "image", true
	}
	if len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}) {
		return "image/png", "image", true
	}
	if len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff {
		return "image/jpeg", "image", true
	}
	if len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return "image/webp", "image", true
	}
	if len(data) >= 12 && string(data[4:8]) == "ftyp" {
		return "video/mp4", "video", true
	}
	if len(data) >= 4 && data[0] == 0x1a && data[1] == 0x45 && data[2] == 0xdf && data[3] == 0xa3 {
		return "video/webm", "video", true
	}
	return "", "", false
}

func (a *App) saveFace(data []byte) (string, string, error) {
	kindType, kind, ok := sniffFace(data)
	if !ok {
		return "", "", os.ErrInvalid
	}
	id := randomID(16)
	dir := filepath.Join(a.social.dir, "faces")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(filepath.Join(dir, id), data, 0o644); err != nil {
		return "", "", err
	}
	a.social.mu.Lock()
	a.social.Faces[id] = faceMeta{Type: kindType, Kind: kind}
	a.social.saveLocked()
	a.social.mu.Unlock()
	return "/v1/face/" + id, kind, nil
}

func (a *App) handleFaceUpload(w http.ResponseWriter, r *http.Request, field string) {
	user, ok := a.viewer(r)
	if !ok {
		writeError(w, r, http.StatusUnauthorized, "нет аккаунта")
		return
	}
	if r.ParseMultipartForm(40<<20) != nil {
		writeError(w, r, http.StatusBadRequest, "файл не прочитался")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "файл не прочитался")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 40<<20))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "файл не прочитался")
		return
	}
	url, kind, err := a.saveFace(data)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "нужна картинка, gif, mp4 или webm")
		return
	}
	a.social.mu.Lock()
	live := a.social.userByID(user.ID)
	if live == nil {
		a.social.mu.Unlock()
		writeError(w, r, http.StatusUnauthorized, "нет аккаунта")
		return
	}
	if field == "banner" {
		live.Banner = url
		live.BannerKind = kind
	} else {
		live.Avatar = url
		live.AvatarKind = kind
	}
	a.social.saveLocked()
	copied := *live
	a.social.mu.Unlock()
	writeJSON(w, r, http.StatusOK, copied)
}

func (a *App) handleAvatar(w http.ResponseWriter, r *http.Request) {
	a.handleFaceUpload(w, r, "avatar")
}

func (a *App) handleBanner(w http.ResponseWriter, r *http.Request) {
	a.handleFaceUpload(w, r, "banner")
}

func (a *App) handleFace(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" || strings.ContainsAny(id, `/\.`) {
		writeError(w, r, http.StatusNotFound, "нет файла")
		return
	}
	a.social.mu.Lock()
	meta, ok := a.social.Faces[id]
	dir := a.social.dir
	a.social.mu.Unlock()
	if !ok {
		writeError(w, r, http.StatusNotFound, "нет файла")
		return
	}
	file, err := os.Open(filepath.Join(dir, "faces", id))
	if err != nil {
		writeError(w, r, http.StatusNotFound, "нет файла")
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		writeError(w, r, http.StatusNotFound, "нет файла")
		return
	}
	w.Header().Set("Content-Type", meta.Type)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeContent(w, r, "", info.ModTime(), file)
}

func (a *App) handleUser(w http.ResponseWriter, r *http.Request) {
	name, ok := cleanUsername(r.PathValue("name"))
	if !ok {
		writeError(w, r, http.StatusNotFound, "нет такого пользователя")
		return
	}
	a.social.mu.Lock()
	defer a.social.mu.Unlock()
	user := a.social.userByName(name)
	if user == nil {
		writeError(w, r, http.StatusNotFound, "нет такого пользователя")
		return
	}
	marks := []socMark{}
	for _, mark := range a.social.Marks {
		if mark.User == user.ID {
			marks = append(marks, mark)
		}
	}
	writeJSON(w, r, http.StatusOK, struct {
		User  socUser   `json:"user"`
		Marks []socMark `json:"marks"`
	}{User: publicUser(*user), Marks: marks})
}

func (a *App) handleMarks(w http.ResponseWriter, r *http.Request) {
	user, ok := a.viewer(r)
	if !ok {
		writeError(w, r, http.StatusUnauthorized, "нет аккаунта")
		return
	}
	var body struct {
		TitleID string `json:"titleId"`
		Name    string `json:"name"`
		Poster  string `json:"poster"`
		Status  string `json:"status"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body) != nil || strings.TrimSpace(body.TitleID) == "" || !validStatus(body.Status) {
		writeError(w, r, http.StatusBadRequest, "плохой статус")
		return
	}
	name, _ := cleanNick(body.Name)
	if name == "" {
		name = strings.TrimSpace(body.Name)
	}
	if utf8Len(name) > 120 {
		name = string([]rune(name)[:120])
	}
	a.social.mu.Lock()
	defer a.social.mu.Unlock()
	next := make([]socMark, 0, len(a.social.Marks)+1)
	for _, mark := range a.social.Marks {
		if mark.User == user.ID && mark.TitleID == body.TitleID {
			continue
		}
		next = append(next, mark)
	}
	if body.Status != "" {
		next = append(next, socMark{
			User: user.ID, TitleID: body.TitleID, Name: name, Poster: body.Poster, Status: body.Status, At: time.Now().UnixMilli(),
		})
	}
	a.social.Marks = next
	a.social.saveLocked()
	writeJSON(w, r, http.StatusOK, map[string]string{"status": body.Status})
}

func utf8Len(value string) int {
	n := 0
	for range value {
		n++
	}
	return n
}

func (a *App) memberLocked(room, user string) bool {
	for _, item := range a.social.Rooms {
		if item.ID == room && item.Host == user {
			return true
		}
	}
	for _, item := range a.social.Invites {
		if item.Room == room && item.To == user && item.State == "accepted" {
			return true
		}
	}
	return false
}

func (a *App) handleRooms(w http.ResponseWriter, r *http.Request) {
	user, ok := a.viewer(r)
	if !ok {
		writeError(w, r, http.StatusUnauthorized, "нет аккаунта")
		return
	}
	if r.Method == http.MethodGet {
		a.social.mu.Lock()
		defer a.social.mu.Unlock()
		list := []socRoom{}
		for _, room := range a.social.Rooms {
			if a.memberLocked(room.ID, user.ID) {
				list = append(list, room)
			}
		}
		writeJSON(w, r, http.StatusOK, list)
		return
	}
	var body struct {
		Username  string `json:"username"`
		TitleName string `json:"titleName"`
		TitleID   string `json:"titleId"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body) != nil {
		writeError(w, r, http.StatusBadRequest, "плохой запрос")
		return
	}
	name, ok := cleanUsername(body.Username)
	if !ok {
		writeError(w, r, http.StatusBadRequest, "нужен @username")
		return
	}
	a.social.mu.Lock()
	defer a.social.mu.Unlock()
	host := a.social.userByID(user.ID)
	if host == nil {
		writeError(w, r, http.StatusUnauthorized, "нет аккаунта")
		return
	}
	retryAt := time.UnixMilli(host.InviteAt).Add(inviteGap)
	if host.InviteAt > 0 && time.Now().Before(retryAt) {
		writeJSON(w, r, http.StatusTooManyRequests, map[string]any{"error": "подождите", "retryAt": retryAt.UnixMilli()})
		return
	}
	if name == host.Username {
		writeError(w, r, http.StatusBadRequest, "себя звать не нужно")
		return
	}
	guest := a.social.userByName(name)
	if guest == nil {
		writeError(w, r, http.StatusNotFound, "нет такого пользователя")
		return
	}
	now := time.Now()
	room := socRoom{ID: randomID(6), Host: host.ID, TitleName: strings.TrimSpace(body.TitleName), TitleID: strings.TrimSpace(body.TitleID), Created: now.UnixMilli()}
	invite := socInvite{ID: randomID(6), Room: room.ID, From: host.ID, To: guest.ID, State: "pending", At: now.UnixMilli()}
	host.InviteAt = now.UnixMilli()
	a.social.Rooms = append(a.social.Rooms, room)
	a.social.Invites = append(a.social.Invites, invite)
	a.social.saveLocked()
	writeJSON(w, r, http.StatusCreated, map[string]any{
		"room":    room,
		"retryAt": now.Add(inviteGap).UnixMilli(),
	})
}

type inviteView struct {
	ID         string `json:"id"`
	Room       string `json:"room"`
	FromNick   string `json:"fromNick"`
	FromUser   string `json:"fromUser"`
	FromAvatar string `json:"fromAvatar,omitempty"`
	AvatarKind string `json:"avatarKind,omitempty"`
	TitleName  string `json:"titleName,omitempty"`
	At         int64  `json:"at"`
}

func (a *App) handleInvites(w http.ResponseWriter, r *http.Request) {
	user, ok := a.viewer(r)
	if !ok {
		writeError(w, r, http.StatusUnauthorized, "нет аккаунта")
		return
	}
	a.social.mu.Lock()
	defer a.social.mu.Unlock()
	list := []inviteView{}
	for _, invite := range a.social.Invites {
		if invite.To != user.ID || invite.State != "pending" {
			continue
		}
		from := a.social.userByID(invite.From)
		if from == nil {
			continue
		}
		view := inviteView{ID: invite.ID, Room: invite.Room, FromNick: from.Nick, FromUser: from.Username, FromAvatar: from.Avatar, AvatarKind: from.AvatarKind, At: invite.At}
		for _, room := range a.social.Rooms {
			if room.ID == invite.Room {
				view.TitleName = room.TitleName
			}
		}
		list = append(list, view)
	}
	writeJSON(w, r, http.StatusOK, list)
}

func (a *App) setInvite(w http.ResponseWriter, r *http.Request, state string) {
	user, ok := a.viewer(r)
	if !ok {
		writeError(w, r, http.StatusUnauthorized, "нет аккаунта")
		return
	}
	id := r.PathValue("id")
	a.social.mu.Lock()
	defer a.social.mu.Unlock()
	for i := range a.social.Invites {
		item := &a.social.Invites[i]
		if item.ID != id || item.To != user.ID || item.State != "pending" {
			continue
		}
		item.State = state
		a.social.saveLocked()
		writeJSON(w, r, http.StatusOK, item)
		return
	}
	writeError(w, r, http.StatusNotFound, "приглашение не найдено")
}

func (a *App) handleInviteAccept(w http.ResponseWriter, r *http.Request) {
	a.setInvite(w, r, "accepted")
}

func (a *App) handleInviteDecline(w http.ResponseWriter, r *http.Request) {
	a.setInvite(w, r, "declined")
}

func (a *App) handleRoom(w http.ResponseWriter, r *http.Request) {
	user, ok := a.viewer(r)
	if !ok {
		writeError(w, r, http.StatusUnauthorized, "нет аккаунта")
		return
	}
	id := r.PathValue("id")
	a.social.mu.Lock()
	defer a.social.mu.Unlock()
	if !a.memberLocked(id, user.ID) {
		writeError(w, r, http.StatusNotFound, "комнаты нет")
		return
	}
	var room socRoom
	found := false
	for _, item := range a.social.Rooms {
		if item.ID == id {
			room = item
			found = true
		}
	}
	if !found {
		writeError(w, r, http.StatusNotFound, "комнаты нет")
		return
	}
	type person struct {
		ID         string `json:"id"`
		Username   string `json:"username"`
		Nick       string `json:"nick"`
		Avatar     string `json:"avatar,omitempty"`
		AvatarKind string `json:"avatarKind,omitempty"`
	}
	people := []person{}
	seen := map[string]bool{}
	add := func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		item := a.social.userByID(id)
		if item == nil {
			return
		}
		people = append(people, person{ID: item.ID, Username: item.Username, Nick: item.Nick, Avatar: item.Avatar, AvatarKind: item.AvatarKind})
	}
	add(room.Host)
	for _, invite := range a.social.Invites {
		if invite.Room == room.ID && invite.State == "accepted" {
			add(invite.To)
		}
	}
	writeJSON(w, r, http.StatusOK, struct {
		Room    socRoom  `json:"room"`
		Members []person `json:"members"`
	}{Room: room, Members: people})
}

func (a *App) handleMessages(w http.ResponseWriter, r *http.Request) {
	user, ok := a.viewer(r)
	if !ok {
		writeError(w, r, http.StatusUnauthorized, "нет аккаунта")
		return
	}
	id := r.PathValue("id")
	if r.Method == http.MethodGet {
		a.social.mu.Lock()
		defer a.social.mu.Unlock()
		if !a.memberLocked(id, user.ID) {
			writeError(w, r, http.StatusNotFound, "комнаты нет")
			return
		}
		list := []socMessage{}
		for _, message := range a.social.Messages {
			if message.Room == id {
				list = append(list, message)
			}
		}
		writeJSON(w, r, http.StatusOK, list)
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body) != nil {
		writeError(w, r, http.StatusBadRequest, "пустое сообщение")
		return
	}
	text := strings.TrimSpace(body.Text)
	if text == "" || utf8.RuneCountInString(text) > 500 {
		writeError(w, r, http.StatusBadRequest, "пустое сообщение")
		return
	}
	for _, char := range text {
		if unicode.IsControl(char) && char != '\n' {
			writeError(w, r, http.StatusBadRequest, "пустое сообщение")
			return
		}
	}
	a.social.mu.Lock()
	defer a.social.mu.Unlock()
	if !a.memberLocked(id, user.ID) {
		writeError(w, r, http.StatusNotFound, "комнаты нет")
		return
	}
	message := socMessage{ID: randomID(6), Room: id, User: user.ID, Text: text, At: time.Now().UnixMilli()}
	a.social.Messages = append(a.social.Messages, message)
	if len(a.social.Messages) > 4000 {
		a.social.Messages = a.social.Messages[len(a.social.Messages)-4000:]
	}
	a.social.saveLocked()
	writeJSON(w, r, http.StatusCreated, message)
}
