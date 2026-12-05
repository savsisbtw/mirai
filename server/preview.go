package main

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func previewVariant(streams map[string]string) string {
	for _, quality := range []string{"720", "480", "1080", "360", "240", "144"} {
		if link := streams[quality]; allowedUpstream(link) {
			return link
		}
	}
	return ""
}

func (a *App) handlePreview(w http.ResponseWriter, r *http.Request) {
	snap := a.snap.Load()
	if snap == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	index, ok := snap.ByID[r.PathValue("id")]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	number := r.URL.Query().Get("episode")
	if number == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	write := func(source, referer, kind string) {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, r, http.StatusOK, map[string]string{
			"kind": kind,
			"url":  publicPrefix(r) + url.QueryEscape(signMedia(source, referer)),
		})
	}
	var kodik, cvh string
	for _, voice := range a.loadVoices(&snap.Entries[index]) {
		for _, episode := range voice.Episodes {
			if episode.N != number {
				continue
			}
			if source := previewVariant(episode.HLS); source != "" {
				write(source, alBase+"/", "hls")
				return
			}
			if link, ok := cleanPlayerURL(episode.URL); ok {
				switch strings.ToLower(voice.Player) {
				case "kodik":
					if kodik == "" {
						kodik = link
					}
				case "cvh":
					if cvh == "" {
						cvh = link
					}
				}
			}
			break
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	for _, link := range []string{kodik, cvh} {
		if link == "" {
			continue
		}
		stream, err := resolvePlayer(ctx, link)
		if err != nil {
			continue
		}
		if source := previewVariant(stream.MP4); source != "" {
			write(source, stream.Referer, "mp4")
			return
		}
		if source := previewVariant(stream.HLS); source != "" {
			write(source, stream.Referer, "hls")
			return
		}
	}
	w.WriteHeader(http.StatusNotFound)
}
