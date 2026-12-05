package cloud

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAnImageTagIsPinnedToItsDigestSoANewImageIsNeverMissed(t *testing.T) {
	digest := "sha256:" + strings.Repeat("ab", 32)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token" && r.URL.Query().Get("scope") == "repository:owner/practicemusic:pull":
			w.Write([]byte(`{"token":"t1"}`))
		case r.Method == http.MethodHead && r.URL.Path == "/v2/owner/practicemusic/manifests/1.2.3-beta.1" && r.Header.Get("Authorization") == "Bearer t1":
			w.Header().Set("Docker-Content-Digest", digest)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	old := registryBase
	registryBase = server.URL
	defer func() { registryBase = old }()

	ctx := context.Background()
	if got := Pin(ctx, "ghcr.io/owner/practicemusic:1.2.3-beta.1"); got != "ghcr.io/owner/practicemusic@"+digest {
		t.Fatalf("pinned to %s", got)
	}
	for _, ref := range []string{
		"ghcr.io/owner/practicemusic:missing",
		"ghcr.io/owner/practicemusic@" + digest,
		"docker.io/library/ubuntu:24.04",
		"ghcr.io/owner/practicemusic",
	} {
		if got := Pin(ctx, ref); got != ref {
			t.Fatalf("%s should be used as it is, got %s", ref, got)
		}
	}
}
