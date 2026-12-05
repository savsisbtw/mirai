package main

import (
	"encoding/base64"
	"net/url"
	"strings"
	"testing"
)

func TestDecodeKodikURL(t *testing.T) {
	link := "https://cdn.example/720.mp4:hls:manifest.m3u8"
	raw := base64.StdEncoding.EncodeToString([]byte(link))
	cipher := caesarShift(raw, (26-18)%26)
	got, shift, ok := decodeKodikURL(cipher, -1)
	if !ok || got != link || shift != 18 {
		t.Fatalf("decoded %q shift %d ok %v", got, shift, ok)
	}
	plain, _, ok := decodeKodikURL("//cdn.example/a.m3u8", 18)
	if !ok || plain != "https://cdn.example/a.m3u8" {
		t.Fatalf("plain: %s %v", plain, ok)
	}
	if _, _, ok := decodeKodikURL("!!!!", -1); ok {
		t.Fatal("garbage must not decode")
	}
}

func TestParseSkipValue(t *testing.T) {
	opening, ending := parseSkipValue("0:30-1:50,22:55-24:05")
	if opening == nil || opening.Start != 30 || opening.Stop != 110 {
		t.Fatalf("opening: %+v", opening)
	}
	if ending == nil || ending.Start != 22*60+55 || ending.Stop != 24*60+5 {
		t.Fatalf("ending: %+v", ending)
	}
}

func TestParseKodikPage(t *testing.T) {
	page := `<script>
var urlParams = '{"d":"yani.tv","d_sign":"aa","pd":"kodikplayer.com","pd_sign":"bb","ref":"https%3A%2F%2Fyani.tv%2F","ref_sign":"cc","translations":false}';
var vInfo = {};
vInfo.type = 'seria';
vInfo.hash = 'abc';
vInfo.id = '15';
playerSettings.skipButton = parseSkipButton("0:10-0:40,20:00-21:00", "anime");
</script>
<script src="/assets/js/app.player_single.js"></script>`
	info, err := parseKodikPage(page, "https://kodikplayer.com/seria/15/abc/720p")
	if err != nil {
		t.Fatal(err)
	}
	if info.video["type"] != "seria" || info.video["id"] != "15" || info.params["d"] != "yani.tv" {
		t.Fatalf("%+v", info.video)
	}
	if info.scriptPath != "/assets/js/app.player_single.js" {
		t.Fatalf("script: %s", info.scriptPath)
	}
	if info.opening == nil || info.opening.Stop != 40 || info.ending == nil || info.ending.Start != 1200 {
		t.Fatalf("skips %+v %+v", info.opening, info.ending)
	}
	ref, err := url.QueryUnescape(info.params["ref"])
	if err != nil || ref != "https://yani.tv/" {
		t.Fatalf("ref %s %v", ref, err)
	}
}

func TestCollectStreams(t *testing.T) {
	page := `new Playerjs({file:"[1080]https://cdn.example/a.m3u8,[720]https://cdn.example/b.m3u8"});`
	got := collectStreams(page, "https://aksor.tv/embed")
	if got["1080"] != "https://cdn.example/a.m3u8" || got["720"] != "https://cdn.example/b.m3u8" {
		t.Fatalf("%v", got)
	}
	bare := collectStreams(`src="https://cdn.example/master.m3u8?token=1"`, "https://aksor.tv/")
	if bare["1080"] != "https://cdn.example/master.m3u8?token=1" {
		t.Fatalf("%v", bare)
	}
}

func TestPickCVH(t *testing.T) {
	items := []cvhItem{
		{Episode: 1, Season: 1, VkID: "unknown-studio"},
		{Studio: "AniLibria", Episode: 2, Season: 1, VkID: "b"},
		{Studio: "AniLibria", Episode: 1, Season: 1, VkID: "a"},
		{Studio: "FumoDub", Episode: 1, Season: 1, VkID: "c"},
	}
	got, ok := pickCVH(items, "1", "AniLibria")
	if !ok || got.VkID != "a" {
		t.Fatalf("%+v %v", got, ok)
	}
	got, ok = pickCVH(items, "1", "fumo")
	if !ok || got.VkID != "c" {
		t.Fatalf("fuzzy %+v %v", got, ok)
	}
	if _, ok := pickCVH(items, "1", "Unavailable"); ok {
		t.Fatal("an unavailable studio should use the embedded player")
	}
	movie, ok := pickCVH([]cvhItem{{Studio: "FumoDub", VkID: "m"}}, "1", "FumoDub")
	if !ok || movie.VkID != "m" {
		t.Fatalf("movie %+v %v", movie, ok)
	}
}

func TestRewritePlayerPage(t *testing.T) {
	page := `<!doctype html><html><head><script src="./js/rmp-vast.min.js?v=2.7"></script><link rel="stylesheet" href="/build/app.css"></head><body><script>const config = JSON.parse('{"ads":{"enabled":true,"preroll":"jsf:rotateP","postroll":"jsf:rotatePO"}}');</script></body></html>`
	out := rewritePlayerPage(page, "https://alloha.yani.tv/?token=1")
	if strings.Contains(out, "rmp-vast") || strings.Contains(out, "jsf:rotate") || strings.Contains(out, `"enabled":true`) {
		t.Fatalf("ads left: %s", out)
	}
	if !strings.Contains(out, `href="https://alloha.yani.tv/build/app.css"`) || !strings.Contains(out, "/v1/up?u=") || !strings.Contains(out, "/v1/ws?u=") {
		t.Fatalf("rewrite: %s", out)
	}
}

func TestPlaylistResponse(t *testing.T) {
	if !playlistResponse("https://cdn.example/a.m3u8", nil) {
		t.Fatal("manifest url")
	}
	if playlistResponse("https://cdn.example/720.mp4:hls:seg-1.ts", []byte{0x47, 0x40}) {
		t.Fatal("segment must stay binary")
	}
	if !playlistResponse("https://cdn.example/720.mp4:hls:manifest.m3u8", []byte("#EXTM3U\n")) {
		t.Fatal("manifest head")
	}
}

func TestMediaTicketAndPlaylist(t *testing.T) {
	token := signMedia("https://cdn.example/ep.m3u8", "https://kodikplayer.com/")
	claim, ok := openMedia(token)
	if !ok || claim.U != "https://cdn.example/ep.m3u8" || claim.R != "https://kodikplayer.com/" {
		t.Fatalf("%+v %v", claim, ok)
	}
	if _, ok := openMedia(token + "x"); ok {
		t.Fatal("tampered token must fail")
	}
	if _, ok := openMedia(signMedia("http://127.0.0.1/a.m3u8", "https://kodikplayer.com/")); ok {
		t.Fatal("local url must fail")
	}
	body := "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\n720.m3u8\n#EXT-X-MEDIA:TYPE=AUDIO,URI=\"audio.m3u8\"\n"
	out := rewritePlaylist(body, "https://cdn.example/master.m3u8", "https://kodikplayer.com/", "http://127.0.0.1:8787/v1/media?t=")
	if strings.Contains(out, "720.m3u8\n") || !strings.Contains(out, "http://127.0.0.1:8787/v1/media?t=") {
		t.Fatalf("%s", out)
	}
	if !strings.Contains(out, `URI="http://127.0.0.1:8787/v1/media?t=`) {
		t.Fatalf("audio uri: %s", out)
	}
}
