package cloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var registryBase = "https://ghcr.io"

const manifestTypes = "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json"

func Pin(ctx context.Context, ref string) string {
	name, tag, ok := ghcrRef(ref)
	if !ok {
		return ref
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	digest, err := lookupDigest(ctx, name, tag)
	if err != nil {
		return ref
	}
	return "ghcr.io/" + name + "@" + digest
}

func ghcrRef(ref string) (string, string, bool) {
	rest, found := strings.CutPrefix(ref, "ghcr.io/")
	if !found || strings.Contains(rest, "@") {
		return "", "", false
	}
	colon := strings.LastIndex(rest, ":")
	if colon <= 0 || colon == len(rest)-1 || strings.Contains(rest[colon:], "/") {
		return "", "", false
	}
	return rest[:colon], rest[colon+1:], true
}

func lookupDigest(ctx context.Context, name, tag string) (string, error) {
	token, err := pullToken(ctx, name)
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, registryBase+"/v2/"+name+"/manifests/"+url.PathEscape(tag), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", manifestTypes)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the registry answered %d", resp.StatusCode)
	}
	digest := resp.Header.Get("Docker-Content-Digest")
	if !strings.HasPrefix(digest, "sha256:") || len(digest) != len("sha256:")+64 {
		return "", errors.New("the registry gave no digest")
	}
	return digest, nil
}

func pullToken(ctx context.Context, name string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, registryBase+"/token?scope="+url.QueryEscape("repository:"+name+":pull"), nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("the registry answered %d", resp.StatusCode)
	}
	var body struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil || body.Token == "" {
		return "", errors.New("the registry gave no token")
	}
	return body.Token, nil
}
