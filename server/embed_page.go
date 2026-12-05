package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	adScriptRe    = regexp.MustCompile(`(?i)<script[^>]+src=['"][^'"]*(?:rmp-vast|adsbygoogle|ima3\.js)[^'"]*['"][^>]*>\s*</script>`)
	jsfSlotRe     = regexp.MustCompile(`jsf:rotate[A-Za-z0-9]*`)
	attrRootRe    = regexp.MustCompile(`(?i)(\s(?:src|href)=['"])(?:\./|/)`)
	headOpenRe    = regexp.MustCompile(`(?i)<head[^>]*>`)
	integrityRe   = regexp.MustCompile(`(?i)\s+integrity=(?:'[^']*'|"[^"]*")`)
	crossOriginRe = regexp.MustCompile(`(?i)\s+crossorigin(?:=(?:'[^']*'|"[^"]*"|[^\s>]+))?`)
)

var upstreamClient = &http.Client{
	Timeout: 20 * time.Second,
	Transport: &http.Transport{
		ForceAttemptHTTP2: false,
		TLSNextProto:      map[string]func(string, *tls.Conn) http.RoundTripper{},
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || req.URL.Scheme != "https" || !allowedStreamHost(req.URL.Hostname()) {
			return http.ErrUseLastResponse
		}
		return nil
	},
}

func needsCleanEmbed(link string) bool {
	parsed, err := url.Parse(link)
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(parsed.Hostname()), "alloha")
}

func preparePlayerPage(ctx context.Context, link string) (string, bool) {
	body, _, err := playerDo(ctx, http.MethodGet, link, "", nil, map[string]string{
		"Referer": "https://yani.tv/",
		"Accept":  "text/html,application/xhtml+xml",
	})
	if err != nil || len(body) < 64 {
		return "", false
	}
	page := rewritePlayerPage(string(body), link)
	if !strings.Contains(strings.ToLower(page), "<head") {
		return "", false
	}
	return page, true
}

func rewritePlayerPage(page, link string) string {
	origin := originOf(link)
	if origin == "" {
		return page
	}
	page = adScriptRe.ReplaceAllString(page, "")
	page = integrityRe.ReplaceAllString(page, "")
	page = crossOriginRe.ReplaceAllString(page, "")
	page = strings.Replace(page, `"ads":{"enabled":true`, `"ads":{"enabled":false`, 1)
	page = jsfSlotRe.ReplaceAllString(page, "")
	root := strings.TrimRight(origin, "/") + "/"
	page = attrRootRe.ReplaceAllString(page, "${1}"+root)
	shim := playerShim(origin, link)
	found := false
	page = headOpenRe.ReplaceAllStringFunc(page, func(match string) string {
		if found {
			return match
		}
		found = true
		return match + shim
	})
	return page
}

func playerShim(origin, page string) string {
	return `<script>(function(){var origin=` + jsQuote(origin) + `;var page=` + jsQuote(page) + `;var ad=/(?:imasdk|doubleclick|googlesyndication|adsbygoogle|adfox|alloviewroll|googleads|adservice)/i;function localHost(host){return host===location.hostname||host==='127.0.0.1'||host==='localhost';}function map(url){var u,player;try{u=new URL(url,origin+'/');player=new URL(origin);}catch(e){return url;}function streamHost(host){host=(host||'').toLowerCase();if(host===player.hostname||localHost(host))return true;var list=['userplay.live','solodcdn.com','okcdn.ru','cdnvideohub.com'];for(var i=0;i<list.length;i++){var item=list[i];if(host===item||host.slice(-item.length-1)==='.'+item)return true;}return false;}if(ad.test(u.hostname+u.pathname))return location.origin+'/v1/blank';if(!streamHost(u.hostname))return u.toString();var path=u.pathname+u.search;var host=localHost(u.hostname)?player.host:u.host;if(u.protocol==='ws:'||u.protocol==='wss:'){var ws='wss://'+player.host+path;var proto=location.protocol==='https:'?'wss://':'ws://';return proto+location.host+'/v1/ws?u='+encodeURIComponent(ws)+'&ref='+encodeURIComponent(page);}return location.origin+'/v1/up?u='+encodeURIComponent('https://'+host+path)+'&ref='+encodeURIComponent(page);}var open=XMLHttpRequest.prototype.open;XMLHttpRequest.prototype.open=function(){var args=Array.prototype.slice.call(arguments);args[1]=map(args[1]);return open.apply(this,args);};if(window.fetch){var send=window.fetch;window.fetch=function(input,init){if(typeof input==='string')input=map(input);else if(input&&input.url)input=new Request(map(input.url),input);return send.call(this,input,init);};}var Orig=WebSocket;function WS(url,protocols){var next=map(url);if(protocols!==undefined)return new Orig(next,protocols);return new Orig(next);}WS.prototype=Orig.prototype;WS.CONNECTING=Orig.CONNECTING;WS.OPEN=Orig.OPEN;WS.CLOSING=Orig.CLOSING;WS.CLOSED=Orig.CLOSED;window.WebSocket=WS;})();</script>`
}

func jsQuote(value string) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func allowedEmbedTarget(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Hostname() == "" {
		return false
	}
	if parsed.Scheme != "https" && parsed.Scheme != "wss" {
		return false
	}
	if parsed.Scheme == "wss" {
		return allowedPlayerHost(parsed.Hostname())
	}
	return allowedStreamHost(parsed.Hostname())
}

func allowedStreamHost(host string) bool {
	host = strings.ToLower(host)
	if allowedPlayerHost(host) {
		return true
	}
	for _, suffix := range []string{"userplay.live", "solodcdn.com", "okcdn.ru", "cdnvideohub.com"} {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return true
		}
	}
	return false
}

func embedReferer(target, ref string) string {
	if allowedEmbedTarget(ref) && strings.HasPrefix(ref, "https://") {
		return ref
	}
	return originOf(target) + "/"
}

func handleBlank(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func handleUpstream(w http.ResponseWriter, r *http.Request) {
	target := strings.TrimSpace(r.URL.Query().Get("u"))
	if !strings.HasPrefix(target, "https://") || !allowedEmbedTarget(target) {
		writeError(w, r, http.StatusBadRequest, "bad upstream")
		return
	}
	var payload []byte
	var err error
	if r.Body != nil && (r.Method == http.MethodPost || r.Method == http.MethodPut) {
		payload, err = io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			writeError(w, r, http.StatusBadGateway, "upstream unavailable")
			return
		}
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, target, bytes.NewReader(payload))
	if err != nil {
		writeError(w, r, http.StatusBadGateway, "upstream unavailable")
		return
	}
	req.ContentLength = int64(len(payload))
	referer := embedReferer(target, r.URL.Query().Get("ref"))
	origin := originOf(referer)
	if origin == "" {
		origin = originOf(target)
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Origin", origin)
	req.Header.Set("Referer", referer)
	for _, key := range []string{"Content-Type", "Borth", "X-Requested-With", "Range", "Authorizations", "Accepts-Controls"} {
		if value := r.Header.Get(key); value != "" {
			req.Header.Set(key, value)
		}
	}
	resp, err := upstreamClient.Do(req)
	if err != nil {
		writeError(w, r, http.StatusBadGateway, "upstream unavailable")
		return
	}
	defer resp.Body.Close()
	reader := bufio.NewReader(resp.Body)
	peek, _ := reader.Peek(32)
	final := target
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}
	if playlistResponse(final, peek) || playlistResponse(target, peek) {
		body, err := io.ReadAll(io.LimitReader(reader, 2<<20))
		if err != nil {
			writeError(w, r, http.StatusBadGateway, "upstream unavailable")
			return
		}
		h := w.Header()
		h.Set("Content-Type", "application/vnd.apple.mpegurl")
		h.Set("Cache-Control", "no-store")
		w.WriteHeader(resp.StatusCode)
		w.Write([]byte(absolutizePlaylist(string(body), final)))
		return
	}
	h := w.Header()
	for _, key := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges"} {
		if value := resp.Header.Get(key); value != "" {
			h.Set(key, value)
		}
	}
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, io.LimitReader(reader, 32<<20))
}

func absolutizePlaylist(body, base string) string {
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
				return `URI="` + abs + `"`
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
		lines[i] = abs
	}
	return strings.Join(lines, "\n")
}

func handleUpstreamSocket(w http.ResponseWriter, r *http.Request) {
	target := strings.TrimSpace(r.URL.Query().Get("u"))
	parsed, err := url.Parse(target)
	if err != nil || parsed.Scheme != "wss" || !allowedPlayerHost(parsed.Hostname()) {
		writeError(w, r, http.StatusBadRequest, "bad socket")
		return
	}
	key := r.Header.Get("Sec-WebSocket-Key")
	if key == "" {
		writeError(w, r, http.StatusBadRequest, "bad socket")
		return
	}
	port := parsed.Port()
	if port == "" {
		port = "443"
	}
	upstream, err := (&tls.Dialer{Config: &tls.Config{ServerName: parsed.Hostname()}}).DialContext(r.Context(), "tcp", net.JoinHostPort(parsed.Hostname(), port))
	if err != nil {
		writeError(w, r, http.StatusBadGateway, "socket unavailable")
		return
	}
	path := parsed.RequestURI()
	if path == "" {
		path = "/"
	}
	version := r.Header.Get("Sec-WebSocket-Version")
	if version == "" {
		version = "13"
	}
	var handshake bytes.Buffer
	fmt.Fprintf(&handshake, "GET %s HTTP/1.1\r\n", path)
	fmt.Fprintf(&handshake, "Host: %s\r\n", parsed.Hostname())
	handshake.WriteString("Upgrade: websocket\r\nConnection: Upgrade\r\n")
	fmt.Fprintf(&handshake, "Sec-WebSocket-Key: %s\r\nSec-WebSocket-Version: %s\r\n", key, version)
	if proto := r.Header.Get("Sec-WebSocket-Protocol"); proto != "" {
		fmt.Fprintf(&handshake, "Sec-WebSocket-Protocol: %s\r\n", proto)
	}
	fmt.Fprintf(&handshake, "Origin: %s\r\nReferer: %s\r\nUser-Agent: %s\r\n\r\n", originOf("https://"+parsed.Hostname()+"/"), embedReferer("https://"+parsed.Hostname()+"/", r.URL.Query().Get("ref")), browserUA)
	upstream.SetDeadline(time.Now().Add(15 * time.Second))
	if _, err = upstream.Write(handshake.Bytes()); err != nil {
		upstream.Close()
		writeError(w, r, http.StatusBadGateway, "socket unavailable")
		return
	}
	reader := bufio.NewReader(upstream)
	var header bytes.Buffer
	for header.Len() < 8192 {
		line, err := reader.ReadSlice('\n')
		header.Write(line)
		if err != nil || bytes.HasSuffix(header.Bytes(), []byte("\r\n\r\n")) {
			break
		}
	}
	if !bytes.HasSuffix(header.Bytes(), []byte("\r\n\r\n")) {
		upstream.Close()
		writeError(w, r, http.StatusBadGateway, "socket unavailable")
		return
	}
	hijack, ok := w.(http.Hijacker)
	if !ok {
		upstream.Close()
		writeError(w, r, http.StatusBadGateway, "socket unavailable")
		return
	}
	client, buffered, err := hijack.Hijack()
	if err != nil {
		upstream.Close()
		return
	}
	upstream.SetDeadline(time.Time{})
	client.SetDeadline(time.Time{})
	buffered.Write(header.Bytes())
	buffered.Flush()
	go func() {
		io.Copy(upstream, buffered)
		upstream.Close()
	}()
	io.Copy(client, reader)
	client.Close()
}
