package api

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kratejs/krate/packages/native/krate"

	"practice-music/api/cloud"
	"practice-music/api/logger"
	"practice-music/api/persist"
	"practice-music/api/refusal"
	"practice-music/api/secret"
)

const (
	cloudLinger   = 45 * time.Second
	cloudMaxLimit = 1000
	cloudImageRef = "ghcr.io/devs-des1re/practicemusic-separator:"
)

type cloudFile struct {
	Enabled bool        `json:"enabled"`
	GPU     string      `json:"gpu"`
	Limit   float64     `json:"limit"`
	Token   []byte      `json:"token"`
	Usage   cloud.Usage `json:"usage"`
}

type CloudView struct {
	Enabled       bool       `json:"enabled"`
	GPU           string     `json:"gpu"`
	GPUs          []CloudGPU `json:"gpus"`
	Limit         float64    `json:"limit"`
	HasToken      bool       `json:"hasToken"`
	KeyStorage    string     `json:"keyStorage"`
	Month         string     `json:"month"`
	Spent         float64    `json:"spent"`
	Songs         int        `json:"songs"`
	PerMinute     float64    `json:"perMinute"`
	PricesChecked string     `json:"pricesChecked"`
	Running       bool       `json:"running"`
}

type CloudGPU struct {
	Name      string  `json:"name"`
	PerMinute float64 `json:"perMinute"`
}

type CloudInput struct {
	Enabled     bool    `json:"enabled"`
	GPU         string  `json:"gpu"`
	Limit       float64 `json:"limit"`
	TokenID     string  `json:"tokenId"`
	TokenSecret string  `json:"tokenSecret"`
	RemoveToken bool    `json:"removeToken"`
}

var CloudStream = krate.NewSignal(CloudView{})

var (
	cloudMu      sync.Mutex
	cloudPath    string
	cloudSaved   cloudFile
	cloudRunner  *cloud.Runner
	cloudNoImage string
)

func cloudImage() string {
	if ref := strings.TrimSpace(os.Getenv("PM_CLOUD_IMAGE")); ref != "" {
		return ref
	}
	return cloudImageRef + Version
}

func loadCloud(dir string) {
	cloudMu.Lock()
	cloudPath = filepath.Join(dir, "cloud.json")
	found, err := persist.Load(cloudPath, &cloudSaved)
	if err != nil {
		logger.Warnf("the cloud settings were not read: %v", err)
		cloudSaved = cloudFile{}
	} else if found {
		saveCloudLocked()
	}
	cloudSaved.GPU = cloud.CleanGPU(cloudSaved.GPU)
	cloudRunner = cloud.NewRunner(cloud.OpenModal, cloudLinger, noteCloudBill)
	ready := cloudSaved.Enabled && len(cloudSaved.Token) > 0
	cloudMu.Unlock()
	if ready {
		go sweepCloud()
	}
	publishCloud()
}

func sweepCloud() {
	cfg, err := cloudConfig()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	stopped, err := cloud.Sweep(ctx, cfg)
	switch {
	case err != nil:
		logger.Warnf("leftover Modal containers were not checked: %v", err)
	case stopped > 0:
		logger.Infof("stopped %d Modal containers left from an earlier run", stopped)
	}
}

func cloudReady() bool {
	cloudMu.Lock()
	defer cloudMu.Unlock()
	return cloudSaved.Enabled && len(cloudSaved.Token) > 0
}

func cloudConfig() (cloud.Config, error) {
	cloudMu.Lock()
	sealed, gpu := cloudSaved.Token, cloudSaved.GPU
	cloudMu.Unlock()
	if len(sealed) == 0 {
		return cloud.Config{}, refusal.New("add a Modal token in Settings, under Cloud separation")
	}
	opened, err := secret.Open(sealed)
	if err != nil {
		logger.Warnf("the Modal token could not be opened: %v", err)
		return cloud.Config{}, refusal.New("the saved Modal token cannot be read on this computer. Enter it again")
	}
	id, key, found := strings.Cut(string(opened), "\n")
	if !found {
		return cloud.Config{}, refusal.New("the saved Modal token is damaged. Enter it again")
	}
	return cloud.Config{TokenID: id, TokenSecret: key, GPU: gpu, Image: cloudImage()}, nil
}

func cloudSpent() (float64, float64) {
	cloudMu.Lock()
	spent, limit := cloudSaved.Usage.In(time.Now()).Dollars, cloudSaved.Limit
	cloudMu.Unlock()
	if cloudRunner != nil {
		gpu, alive := cloudRunner.Alive()
		spent += cloud.Cost(gpu, alive)
	}
	return spent, limit
}

func cloudEstimate(songSeconds, timed float64, known bool) (string, float64) {
	cloudMu.Lock()
	gpu := cloudSaved.GPU
	cloudMu.Unlock()
	if !known {
		timed = cloud.Guess(songSeconds)
	}
	return gpu, cloud.Cost(gpu, timed)
}

func cloudOverLimit() bool {
	spent, limit := cloudSpent()
	return cloud.OverLimit(limit, spent)
}

func noteCloudBill(gpu string, seconds float64) {
	cloudMu.Lock()
	cloudSaved.Usage = cloudSaved.Usage.Billed(time.Now(), gpu, seconds)
	saveCloudLocked()
	cloudMu.Unlock()
	logger.Infof("a Modal container ran for %.0f s on %s, about $%.3f", seconds, gpu, cloud.Cost(gpu, seconds))
	publishCloud()
}

func noteCloudSong() {
	cloudMu.Lock()
	cloudSaved.Usage = cloudSaved.Usage.Separated(time.Now())
	saveCloudLocked()
	cloudMu.Unlock()
	publishCloud()
}

func saveCloudLocked() {
	if cloudPath == "" {
		return
	}
	if err := persist.Save(cloudPath, cloudSaved); err != nil {
		logger.Warnf("the cloud settings were not saved: %v", err)
	}
}

func cloudGPUs() []CloudGPU {
	out := []CloudGPU{}
	for _, gpu := range cloud.GPUs() {
		out = append(out, CloudGPU{Name: gpu, PerMinute: cloud.PerSecond(gpu) * 60})
	}
	return out
}

func noteCloudFailure(err error) {
	if !errors.Is(err, cloud.ErrNoImage) {
		return
	}
	cloudMu.Lock()
	cloudNoImage = cloudImage()
	cloudMu.Unlock()
}

func cloudImageMissing() bool {
	cloudMu.Lock()
	defer cloudMu.Unlock()
	return cloudNoImage != "" && cloudNoImage == cloudImage()
}

func cloudView() CloudView {
	spent, _ := cloudSpent()
	cloudMu.Lock()
	defer cloudMu.Unlock()
	usage := cloudSaved.Usage.In(time.Now())
	return CloudView{
		Enabled: cloudSaved.Enabled, GPU: cloudSaved.GPU, GPUs: cloudGPUs(), Limit: cloudSaved.Limit,
		HasToken: len(cloudSaved.Token) > 0, KeyStorage: secret.Description,
		Month: usage.Month, Spent: spent, Songs: usage.Songs, PerMinute: cloud.PerSecond(cloudSaved.GPU) * 60,
		PricesChecked: cloud.PricesChecked, Running: cloudRunner != nil && cloudRunner.Open(),
	}
}

func publishCloud() CloudView {
	view := cloudView()
	CloudStream.Set(view)
	return view
}

func CloudGet() CloudView {
	boot()
	return publishCloud()
}

func cleanToken(value string) (string, error) {
	value = strings.TrimSpace(value)
	if strings.ContainsAny(value, " \t\r\n") || len(value) > 200 {
		return "", refusal.New("the Modal token looks wrong. Copy the token ID and secret again from Modal")
	}
	return value, nil
}

func CloudSave(in CloudInput) (CloudView, error) {
	boot()
	id, err := cleanToken(in.TokenID)
	if err != nil {
		return cloudView(), err
	}
	key, err := cleanToken(in.TokenSecret)
	if err != nil {
		return cloudView(), err
	}
	if (id == "") != (key == "") {
		return cloudView(), refusal.New("enter both the token ID and the token secret")
	}
	if in.Limit < 0 || in.Limit > cloudMaxLimit {
		return cloudView(), refusal.Errorf("the monthly limit must be between 0 and %d dollars", cloudMaxLimit)
	}
	var sealed []byte
	if id != "" {
		if sealed, err = secret.Seal([]byte(id + "\n" + key)); err != nil {
			return cloudView(), refusal.Errorf("the token could not be protected, so it was not saved: %w", err)
		}
	}
	cloudMu.Lock()
	old := cloudSaved
	next := old
	next.Enabled, next.GPU, next.Limit = in.Enabled, cloud.CleanGPU(in.GPU), in.Limit
	switch {
	case sealed != nil:
		next.Token = sealed
	case in.RemoveToken:
		next.Token = nil
	}
	if next.Enabled && len(next.Token) == 0 {
		cloudMu.Unlock()
		if sealed != nil {
			secret.Forget(sealed)
		}
		return cloudView(), refusal.New("add a Modal token to turn on cloud separation")
	}
	cloudSaved = next
	cloudNoImage = ""
	saveCloudLocked()
	cloudMu.Unlock()
	if len(old.Token) > 0 && string(old.Token) != string(next.Token) {
		secret.Forget(old.Token)
	}
	if string(old.Token) != string(next.Token) || old.GPU != next.GPU || !next.Enabled {
		cloudRunner.Close()
	}
	refreshSeparationTools()
	logger.Infof("cloud separation saved, on %v, %s", next.Enabled, next.GPU)
	return publishCloud(), nil
}

func CloudTest() (string, error) {
	boot()
	cfg, err := cloudConfig()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := cloud.Check(ctx, cfg); err != nil {
		return "", refusal.New(err.Error())
	}
	return "Modal accepted the token.", nil
}
