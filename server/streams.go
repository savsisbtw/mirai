package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
)

const browserUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
const cvhReferer = "https://ru.yummyani.me/"

var playerClient = &http.Client{
	Timeout: 12 * time.Second,
	Transport: &http.Transport{
		MaxIdleConns:        32,
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     30 * time.Second,
	},
}

var mediaClient = &http.Client{
	Timeout: 45 * time.Second,
	Transport: &http.Transport{
		MaxIdleConns:        64,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     60 * time.Second,
	},
}

var (
	urlParamsSQ    = regexp.MustCompile(`(?s)urlParams\s*=\s*'(\{.*?\})'`)
	urlParamsDQ    = regexp.MustCompile(`(?s)urlParams\s*=\s*"(\{.*?\})"`)
	vInfoField     = regexp.MustCompile(`\.(type|hash|id)\s*=\s*['"]([^'"]+)['"]`)
	playerScriptRe = regexp.MustCompile(`['"](/assets/js/app\.player[^'"]+\.js)['"]`)
	anyScriptRe    = regexp.MustCompile(`<script[^>]+src=['"](/assets/js/[^'"]+\.js)['"]`)
	ajaxURLRe      = regexp.MustCompile(`url:\s*atob\(['"]([^'"]+)['"]\)`)
	skipButtonRe   = regexp.MustCompile(`parseSkipButton\(\s*['"]([^'"]*)['"]`)
	fileFieldRe    = regexp.MustCompile(`(?i)\bfile\s*:\s*["']([^"']+)["']`)
	qualityListRe  = regexp.MustCompile(`\[(\d{3,4})\](https?:[^,\s"'\\]+)`)
	absM3U8Re      = regexp.MustCompile(`https?:[^"'\\\s<>]+\.m3u8[^"'\\\s<>]*`)
	protoM3U8Re    = regexp.MustCompile(`//[^"'\\\s<>]+\.m3u8[^"'\\\s<>]*`)
	iframeSrcRe    = regexp.MustCompile(`(?i)<iframe[^>]+src=['"]([^'"]+)['"]`)
	uriAttrRe      = regexp.MustCompile(`URI="([^"]+)"`)
	kodikPostPaths sync.Map
	kodikShift     atomic.Int32
	mediaKeyOnce   sync.Once
	mediaKey       []byte
)

type resolvedStream struct {
	HLS     map[string]string
	MP4     map[string]string
	Referer string
	Opening *Skip
	Ending  *Skip
}

type kodikPage struct {
	params     map[string]string
	video      map[string]string
	scriptPath string
	opening    *Skip
	ending     *Skip
}

type mediaClaim struct {
	U string `json:"u"`
	R string `json:"r"`
	E int64  `json:"e"`
}

func loadMediaKey() []byte {
	mediaKeyOnce.Do(func() {
		mediaKey = make([]byte, 32)
		if _, err := rand.Read(mediaKey); err != nil {
			mediaKey = []byte("mirai-local-media-key-fallback!!")
		}
	})
	return mediaKey
}

func signMedia(target, referer string) string {
	raw, _ := json.Marshal(mediaClaim{U: target, R: referer, E: time.Now().Add(20 * time.Minute).Unix()})
	payload := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, loadMediaKey())
	mac.Write([]byte(payload))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:16])
	return payload + "." + sig
}

func openMedia(token string) (mediaClaim, bool) {
	payload, sig, ok := strings.Cut(token, ".")
	if !ok || payload == "" || sig == "" {
		return mediaClaim{}, false
	}
	mac := hmac.New(sha256.New, loadMediaKey())
	mac.Write([]byte(payload))
	want := base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:16])
	if !hmac.Equal([]byte(sig), []byte(want)) {
		return mediaClaim{}, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return mediaClaim{}, false
	}
	var claim mediaClaim
	if json.Unmarshal(raw, &claim) != nil || time.Now().Unix() > claim.E {
		return mediaClaim{}, false
	}
	if !allowedUpstream(claim.U) {
		return mediaClaim{}, false
	}
	return claim, true
}

func allowedUpstream(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	switch host {
	case "localhost", "127.0.0.1", "::1":
		return false
	}
	return true
}

func playerDo(ctx context.Context, method, target, contentType string, body []byte, headers map[string]string) ([]byte, int, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "*/*")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := playerClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode >= 400 {
		return data, resp.StatusCode, fmt.Errorf("%s: status %d", target, resp.StatusCode)
	}
	return data, resp.StatusCode, nil
}

func originOf(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}
	return parsed.Scheme + "://" + parsed.Host
}

func forceHTTPS(raw string) string {
	if strings.HasPrefix(raw, "//") {
		return "https:" + raw
	}
	return raw
}

func absoluteRef(base, ref string) string {
	if strings.HasPrefix(ref, "https://") || strings.HasPrefix(ref, "http://") {
		if strings.HasPrefix(ref, "http://") {
			return "https://" + strings.TrimPrefix(ref, "http://")
		}
		return ref
	}
	if strings.HasPrefix(ref, "//") {
		return "https:" + ref
	}
	baseURL, err := url.Parse(base)
	refURL, err2 := url.Parse(ref)
	if err != nil || err2 != nil {
		return ref
	}
	return baseURL.ResolveReference(refURL).String()
}

func caesarShift(text string, shift int) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	shift = ((shift % 26) + 26) % 26
	var out strings.Builder
	out.Grow(len(text))
	for _, char := range text {
		upper := char
		lower := false
		if char >= 'a' && char <= 'z' {
			upper = char - ('a' - 'A')
			lower = true
		}
		index := strings.IndexRune(alphabet, upper)
		if index < 0 {
			out.WriteRune(char)
			continue
		}
		next := rune(alphabet[(index+shift)%26])
		if lower {
			next = next + ('a' - 'A')
		}
		out.WriteRune(next)
	}
	return out.String()
}

func b64Decode(value string) ([]byte, error) {
	value = strings.TrimRight(value, "=")
	if pad := (4 - len(value)%4) % 4; pad > 0 {
		value += strings.Repeat("=", pad)
	}
	if out, err := base64.StdEncoding.DecodeString(value); err == nil {
		return out, nil
	}
	return base64.URLEncoding.DecodeString(value)
}

func decodeKodikURL(value string, known int) (string, int, bool) {
	if strings.Contains(value, ":hls:manifest.m3u8") || strings.HasPrefix(value, "http") || strings.HasPrefix(value, "//") {
		shift := known
		if shift < 0 {
			shift = 0
		}
		return forceHTTPS(value), shift, true
	}
	shifts := make([]int, 0, 27)
	if known >= 0 {
		shifts = append(shifts, known)
	}
	for i := 0; i < 26; i++ {
		if known >= 0 && i == known {
			continue
		}
		shifts = append(shifts, i)
	}
	for _, shift := range shifts {
		decoded, err := b64Decode(caesarShift(value, shift))
		if err != nil || len(decoded) == 0 || len(decoded) > 4096 {
			continue
		}
		text := string(decoded)
		if strings.ContainsAny(text, "\x00\n\r") {
			continue
		}
		if strings.HasPrefix(text, "//") || strings.HasPrefix(text, "http") {
			return forceHTTPS(text), shift, true
		}
	}
	return "", 0, false
}

func timecodeSeconds(value string) (int, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, false
	}
	total := 0
	for _, part := range strings.Split(value, ":") {
		part = strings.TrimSpace(part)
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 {
			return 0, false
		}
		total = total*60 + number
	}
	return total, true
}

func parseSkipValue(value string) (*Skip, *Skip) {
	var ranges []*Skip
	for _, chunk := range strings.Split(value, ",") {
		startRaw, stopRaw, ok := strings.Cut(strings.TrimSpace(chunk), "-")
		if !ok {
			continue
		}
		start, okStart := timecodeSeconds(startRaw)
		stop, okStop := timecodeSeconds(stopRaw)
		if !okStart || !okStop || stop <= start {
			continue
		}
		ranges = append(ranges, &Skip{Start: start, Stop: stop})
	}
	var opening, ending *Skip
	if len(ranges) > 0 {
		opening = ranges[0]
	}
	if len(ranges) > 1 {
		ending = ranges[len(ranges)-1]
	}
	return opening, ending
}

func qualityLabel(value string) string {
	var b strings.Builder
	for _, r := range value {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if b.Len() > 0 {
			break
		}
	}
	if b.Len() < 3 {
		return ""
	}
	return b.String()
}

func isHLS(src, kind string) bool {
	text := strings.ToLower(src + " " + kind)
	return strings.Contains(text, "m3u8") || strings.Contains(text, "mpegurl") || strings.Contains(text, ":hls:")
}

func parseKodikPage(text, pageURL string) (kodikPage, error) {
	raw := ""
	if match := urlParamsSQ.FindStringSubmatch(text); len(match) == 2 {
		raw = match[1]
	} else if match := urlParamsDQ.FindStringSubmatch(text); len(match) == 2 {
		raw = match[1]
	}
	if raw == "" {
		return kodikPage{}, fmt.Errorf("kodik: no urlParams")
	}
	var rawParams map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &rawParams) != nil {
		return kodikPage{}, fmt.Errorf("kodik: bad urlParams")
	}
	params := map[string]string{}
	for key, value := range rawParams {
		text := strings.TrimSpace(string(value))
		if strings.HasPrefix(text, `"`) {
			var decoded string
			if json.Unmarshal(value, &decoded) == nil {
				text = decoded
			}
		}
		params[key] = text
	}
	video := map[string]string{}
	for _, match := range vInfoField.FindAllStringSubmatch(text, -1) {
		if video[match[1]] == "" {
			video[match[1]] = match[2]
		}
	}
	if video["type"] == "" || video["hash"] == "" || video["id"] == "" {
		return kodikPage{}, fmt.Errorf("kodik: no video info")
	}
	scriptPath := ""
	if match := playerScriptRe.FindStringSubmatch(text); len(match) == 2 {
		scriptPath = match[1]
	} else if match := anyScriptRe.FindStringSubmatch(text); len(match) == 2 {
		scriptPath = match[1]
	}
	opening, ending := parseSkipValue("")
	if match := skipButtonRe.FindStringSubmatch(text); len(match) == 2 {
		opening, ending = parseSkipValue(match[1])
	}
	_ = pageURL
	return kodikPage{params: params, video: video, scriptPath: scriptPath, opening: opening, ending: ending}, nil
}

func kodikEndpoint(ctx context.Context, pageURL, scriptPath string) string {
	if scriptPath == "" {
		return "/ftor"
	}
	scriptURL := absoluteRef(pageURL, scriptPath)
	if cached, ok := kodikPostPaths.Load(scriptURL); ok {
		return cached.(string)
	}
	body, _, err := playerDo(ctx, http.MethodGet, scriptURL, "", nil, map[string]string{"Referer": pageURL})
	if err != nil {
		return "/ftor"
	}
	encoded := ""
	if match := ajaxURLRe.FindSubmatch(body); len(match) == 2 {
		encoded = string(match[1])
	}
	path := "/ftor"
	if decoded, err := base64.StdEncoding.DecodeString(encoded); err == nil {
		got := string(decoded)
		if strings.HasPrefix(got, "/") && !strings.Contains(got, "..") {
			path = got
		}
	}
	kodikPostPaths.Store(scriptURL, path)
	return path
}

func resolveKodik(ctx context.Context, link string) (resolvedStream, error) {
	page, _, err := playerDo(ctx, http.MethodGet, link, "", nil, map[string]string{"Referer": "https://yani.tv/"})
	if err != nil {
		return resolvedStream{}, err
	}
	info, err := parseKodikPage(string(page), link)
	if err != nil {
		return resolvedStream{}, err
	}
	for _, key := range []string{"d", "d_sign", "pd", "pd_sign", "ref_sign"} {
		if info.params[key] == "" {
			return resolvedStream{}, fmt.Errorf("kodik: missing %s", key)
		}
	}
	ref, _ := url.QueryUnescape(info.params["ref"])
	form := url.Values{}
	form.Set("hash", info.video["hash"])
	form.Set("id", info.video["id"])
	form.Set("type", info.video["type"])
	form.Set("d", info.params["d"])
	form.Set("d_sign", info.params["d_sign"])
	form.Set("pd", info.params["pd"])
	form.Set("pd_sign", info.params["pd_sign"])
	form.Set("ref", ref)
	form.Set("ref_sign", info.params["ref_sign"])
	form.Set("bad_user", "true")
	form.Set("cdn_is_working", "true")
	endpoint := originOf(link) + kodikEndpoint(ctx, link, info.scriptPath)
	answer, _, err := playerDo(ctx, http.MethodPost, endpoint, "application/x-www-form-urlencoded", []byte(form.Encode()), map[string]string{
		"Referer":          link,
		"Origin":           originOf(link),
		"X-Requested-With": "XMLHttpRequest",
		"Accept":           "application/json, text/javascript, */*; q=0.01",
	})
	if err != nil {
		return resolvedStream{}, err
	}
	var payload struct {
		Links map[string]json.RawMessage `json:"links"`
		Error any                        `json:"error"`
	}
	if json.Unmarshal(answer, &payload) != nil || len(payload.Links) == 0 {
		return resolvedStream{}, fmt.Errorf("kodik: no links")
	}
	known := int(kodikShift.Load()) - 1
	hls := map[string]string{}
	for key, raw := range payload.Links {
		var list []struct {
			Src  string `json:"src"`
			Type string `json:"type"`
		}
		if json.Unmarshal(raw, &list) != nil {
			var one struct {
				Src  string `json:"src"`
				Type string `json:"type"`
			}
			if json.Unmarshal(raw, &one) == nil && one.Src != "" {
				list = append(list, one)
			}
		}
		for _, item := range list {
			if item.Src == "" {
				continue
			}
			decoded, shift, ok := decodeKodikURL(item.Src, known)
			if !ok || !isHLS(decoded, item.Type) {
				continue
			}
			kodikShift.Store(int32(shift + 1))
			known = shift
			label := qualityLabel(key)
			if label == "" {
				label = qualityLabel(decoded)
			}
			if label == "" {
				label = "1080"
			}
			if _, exists := hls[label]; !exists {
				hls[label] = decoded
			}
			break
		}
	}
	if len(hls) == 0 {
		return resolvedStream{}, fmt.Errorf("kodik: empty playlist")
	}
	referer := originOf(link) + "/"
	return resolvedStream{HLS: hls, Referer: referer, Opening: info.opening, Ending: info.ending}, nil
}

func collectStreams(text, base string) map[string]string {
	text = html.UnescapeString(strings.ReplaceAll(text, `\/`, `/`))
	found := map[string]string{}
	add := func(label, raw string) {
		raw = forceHTTPS(strings.TrimSpace(raw))
		if !isHLS(raw, "") || !allowedUpstream(absoluteRef(base, raw)) {
			return
		}
		link := absoluteRef(base, raw)
		if label == "" {
			label = qualityLabel(link)
		}
		if label == "" {
			label = "1080"
		}
		if _, exists := found[label]; !exists {
			found[label] = link
		}
	}
	for _, match := range qualityListRe.FindAllStringSubmatch(text, -1) {
		add(match[1], match[2])
	}
	for _, match := range fileFieldRe.FindAllStringSubmatch(text, -1) {
		add(qualityLabel(match[1]), match[1])
	}
	for _, match := range absM3U8Re.FindAllString(text, -1) {
		add("", match)
	}
	for _, match := range protoM3U8Re.FindAllString(text, -1) {
		add("", match)
	}
	return found
}

func resolvePage(ctx context.Context, link string) (resolvedStream, error) {
	body, _, err := playerDo(ctx, http.MethodGet, link, "", nil, map[string]string{"Referer": "https://yani.tv/"})
	if err != nil {
		return resolvedStream{}, err
	}
	text := string(body)
	if match := iframeSrcRe.FindStringSubmatch(text); len(match) == 2 {
		next, ok := cleanPlayerURL(html.UnescapeString(match[1]))
		if ok && strings.Contains(strings.ToLower(next), "kodik") && next != link {
			return resolveKodik(ctx, next)
		}
	}
	hls := collectStreams(text, link)
	if len(hls) == 0 {
		return resolvedStream{}, fmt.Errorf("player: no stream")
	}
	referer := originOf(link) + "/"
	return resolvedStream{HLS: hls, Referer: referer}, nil
}

func resolvePlayer(ctx context.Context, link string) (resolvedStream, error) {
	host := ""
	if parsed, err := url.Parse(link); err == nil {
		host = strings.ToLower(parsed.Hostname())
	}
	if strings.Contains(host, "kodik") {
		return resolveKodik(ctx, link)
	}
	if strings.Contains(host, "yummyani.me") || strings.Contains(link, "iframeCVH") {
		if got, err := resolveCVH(ctx, link); err == nil {
			return got, nil
		}
	}
	return resolvePage(ctx, link)
}

type cvhItem struct {
	Studio  string `json:"voiceStudio"`
	Episode int    `json:"episode"`
	Season  int    `json:"season"`
	VkID    string `json:"vkId"`
}

func normName(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func pickCVH(items []cvhItem, episode, studio string) (cvhItem, bool) {
	wantEp, _ := strconv.Atoi(strings.TrimSpace(episode))
	var pool []cvhItem
	var movies []cvhItem
	for _, item := range items {
		if item.VkID == "" {
			continue
		}
		if item.Episode == 0 {
			movies = append(movies, item)
		}
		if wantEp > 0 && item.Episode != wantEp {
			continue
		}
		pool = append(pool, item)
	}
	if len(pool) == 0 {
		pool = movies
	}
	if len(pool) == 0 {
		return cvhItem{}, false
	}
	want := normName(studio)
	if want != "" {
		for _, item := range pool {
			if normName(item.Studio) == want {
				return item, true
			}
		}
		for _, item := range pool {
			name := normName(item.Studio)
			if name != "" && (strings.Contains(name, want) || strings.Contains(want, name)) {
				return item, true
			}
		}
		return cvhItem{}, false
	}
	sortCVH(pool)
	return pool[0], true
}

func sortCVH(items []cvhItem) {
	for i := 1; i < len(items); i++ {
		item := items[i]
		j := i
		for j > 0 && (items[j-1].Season > item.Season || (items[j-1].Season == item.Season && items[j-1].Episode > item.Episode)) {
			items[j] = items[j-1]
			j--
		}
		items[j] = item
	}
}

func resolveCVH(ctx context.Context, link string) (resolvedStream, error) {
	parsed, err := url.Parse(link)
	if err != nil {
		return resolvedStream{}, err
	}
	query := parsed.Query()
	id := strings.TrimSpace(query.Get("anime_id"))
	if id == "" {
		return resolvedStream{}, fmt.Errorf("cvh: no id")
	}
	headers := map[string]string{
		"Referer":    cvhReferer,
		"Accept":     "application/json",
		"User-Agent": userAgent,
	}
	playlistURL := "https://plapi.cdnvideohub.com/api/v1/player/sv/playlist?pub=745&aggr=mali&id=" + url.QueryEscape(id)
	body, _, err := playerDo(ctx, http.MethodGet, playlistURL, "", nil, headers)
	if err != nil {
		return resolvedStream{}, err
	}
	var playlist struct {
		Items []cvhItem `json:"items"`
	}
	if json.Unmarshal(body, &playlist) != nil || len(playlist.Items) == 0 {
		return resolvedStream{}, fmt.Errorf("cvh: empty playlist")
	}
	studio := query.Get("dubbing_code")
	if studio == "" {
		studio = query.Get("dubbing")
	}
	chosen, ok := pickCVH(playlist.Items, query.Get("episode"), studio)
	if !ok {
		return resolvedStream{}, fmt.Errorf("cvh: episode not found")
	}
	videoURL := "https://plapi.cdnvideohub.com/api/v1/player/sv/video/" + url.PathEscape(chosen.VkID)
	body, _, err = playerDo(ctx, http.MethodGet, videoURL, "", nil, headers)
	if err != nil {
		return resolvedStream{}, err
	}
	var payload struct {
		Sources struct {
			HLS    string `json:"hlsUrl"`
			FullHD string `json:"mpegFullHdUrl"`
			High   string `json:"mpegHighUrl"`
			Medium string `json:"mpegMediumUrl"`
			Low    string `json:"mpegLowUrl"`
			Lowest string `json:"mpegLowestUrl"`
			Tiny   string `json:"mpegTinyUrl"`
		} `json:"sources"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return resolvedStream{}, fmt.Errorf("cvh: invalid response: %w", err)
	}
	src := payload.Sources
	mp4 := map[string]string{}
	for quality, link := range map[string]string{
		"1080": src.FullHD, "720": src.High, "480": src.Medium,
		"360": src.Low, "240": src.Lowest, "144": src.Tiny,
	} {
		if allowedUpstream(link) {
			mp4[quality] = link
		}
	}
	if len(mp4) > 0 {
		return resolvedStream{MP4: mp4, Referer: cvhReferer}, nil
	}
	if !allowedUpstream(src.HLS) {
		return resolvedStream{}, fmt.Errorf("cvh: no stream")
	}
	return resolvedStream{HLS: map[string]string{"1080": src.HLS}, Referer: cvhReferer}, nil
}

func publicPrefix(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host + "/v1/media?t="
}

func handleStream(w http.ResponseWriter, r *http.Request) {
	link, ok := cleanPlayerURL(r.URL.Query().Get("u"))
	if !ok {
		writeError(w, r, http.StatusBadRequest, "bad player url")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	got, err := resolvePlayer(ctx, link)
	if err != nil {
		writeError(w, r, http.StatusBadGateway, "stream unavailable")
		return
	}
	prefix := publicPrefix(r)
	proxy := func(variants map[string]string) map[string]string {
		links := make(map[string]string, len(variants))
		for quality, src := range variants {
			if allowedUpstream(src) {
				links[quality] = prefix + url.QueryEscape(signMedia(src, got.Referer))
			}
		}
		return links
	}
	hls, mp4 := proxy(got.HLS), proxy(got.MP4)
	if len(hls)+len(mp4) == 0 {
		writeError(w, r, http.StatusBadGateway, "stream unavailable")
		return
	}
	writeJSON(w, r, http.StatusOK, struct {
		HLS     map[string]string `json:"hls,omitempty"`
		MP4     map[string]string `json:"mp4,omitempty"`
		Opening *Skip             `json:"opening,omitempty"`
		Ending  *Skip             `json:"ending,omitempty"`
	}{HLS: hls, MP4: mp4, Opening: got.Opening, Ending: got.Ending})
}

func rewritePlaylist(body, base, referer, prefix string) string {
	text := strings.ReplaceAll(body, "\r\n", "\n")
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if uriAttrRe.MatchString(line) {
			lines[i] = uriAttrRe.ReplaceAllStringFunc(line, func(match string) string {
				parts := uriAttrRe.FindStringSubmatch(match)
				if len(parts) != 2 {
					return match
				}
				abs := absoluteRef(base, parts[1])
				if !allowedUpstream(abs) {
					return match
				}
				return `URI="` + prefix + url.QueryEscape(signMedia(abs, referer)) + `"`
			})
			continue
		}
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		abs := absoluteRef(base, trim)
		if !allowedUpstream(abs) {
			continue
		}
		lines[i] = prefix + url.QueryEscape(signMedia(abs, referer))
	}
	return strings.Join(lines, "\n")
}

func playlistResponse(target string, head []byte) bool {
	trimmed := bytes.TrimSpace(head)
	if bytes.HasPrefix(trimmed, []byte("#EXTM3U")) {
		return true
	}
	if len(trimmed) > 0 && trimmed[0] == 0x47 {
		return false
	}
	low := strings.ToLower(target)
	if strings.Contains(low, ":hls:seg") {
		return false
	}
	return strings.Contains(low, ".m3u8") || strings.Contains(low, ":hls:manifest")
}

func handleMedia(w http.ResponseWriter, r *http.Request) {
	claim, ok := openMedia(r.URL.Query().Get("t"))
	if !ok {
		writeError(w, r, http.StatusBadRequest, "bad media url")
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, claim.U, nil)
	if err != nil {
		writeError(w, r, http.StatusBadGateway, "media unavailable")
		return
	}
	agent := browserUA
	if claim.R == cvhReferer {
		agent = userAgent
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Referer", claim.R)
	if origin := originOf(claim.R); origin != "" && claim.R != cvhReferer {
		req.Header.Set("Origin", origin)
	}
	if value := r.Header.Get("Range"); value != "" {
		req.Header.Set("Range", value)
	}
	resp, err := mediaClient.Do(req)
	if err != nil {
		writeError(w, r, http.StatusBadGateway, "media unavailable")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		writeError(w, r, http.StatusBadGateway, "media unavailable")
		return
	}
	reader := bufio.NewReader(resp.Body)
	peek, _ := reader.Peek(32)
	final := claim.U
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}
	contentType := resp.Header.Get("Content-Type")
	if playlistResponse(claim.U, peek) || playlistResponse(final, peek) {
		body, err := io.ReadAll(io.LimitReader(reader, 2<<20))
		if err != nil {
			writeError(w, r, http.StatusBadGateway, "media unavailable")
			return
		}
		rewritten := rewritePlaylist(string(body), final, claim.R, publicPrefix(r))
		h := w.Header()
		h.Set("Content-Type", "application/vnd.apple.mpegurl")
		h.Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(rewritten))
		return
	}
	h := w.Header()
	if strings.Contains(strings.ToLower(contentType), "mpegurl") || strings.Contains(strings.ToLower(claim.U), ":hls:seg") {
		contentType = "video/mp2t"
	}
	if contentType != "" {
		h.Set("Content-Type", contentType)
	}
	if value := resp.Header.Get("Content-Length"); value != "" {
		h.Set("Content-Length", value)
	}
	if value := resp.Header.Get("Content-Range"); value != "" {
		h.Set("Content-Range", value)
	}
	if value := resp.Header.Get("Accept-Ranges"); value != "" {
		h.Set("Accept-Ranges", value)
	}
	h.Set("Cache-Control", "private, max-age=120")
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, reader)
}
