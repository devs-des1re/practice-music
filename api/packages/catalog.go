package packages

type Download struct {
	Name   string
	URL    string
	Bytes  int64
	SHA256 string
}

type Layout int

const (
	LayoutPick Layout = iota
	LayoutFlat
	LayoutSingle
)

const (
	FFmpeg       = "ffmpeg"
	Engine       = "separator"
	SixPart      = "model-six"
	DrumSplit    = "model-drumsplit"
	Vocals       = "model-vocals"
	SplitProgram = "stems-split"
)

type Spec struct {
	ID       string
	Name     string
	Version  string
	Purpose  string
	Licence  string
	Source   string
	Warning  string
	Hint     string
	Files    []Download
	Layout   Layout
	Keep     []string
	Required []string
	Programs []string
	Probe    []string
}

func exe(goos, name string) string {
	if goos == "windows" {
		return name + ".exe"
	}
	return name
}

func pick(key string) []Download { return downloads[key] }

func ffmpegSpec(goos, goarch string) Spec {
	spec := Spec{
		ID: FFmpeg, Name: "ffmpeg and ffprobe", Version: "9.1",
		Purpose: "Reads and converts audio and video. Needed to read song details, make artwork and even out loudness.",
		Licence: "GPL version 3", Source: "https://www.gyan.dev/ffmpeg/builds/",
		Layout: LayoutPick, Programs: []string{"ffmpeg", "ffprobe"},
	}
	switch {
	case goos == "windows" && goarch == "amd64":
		spec.Files = pick("ffmpegWindows")
		spec.Keep = []string{"ffmpeg.exe", "ffprobe.exe", "LICENSE"}
		spec.Required = []string{"ffmpeg.exe", "ffprobe.exe"}
	case goos == "darwin":
		spec.Version, spec.Source = "", "https://ffmpeg.org/download.html"
		spec.Hint = "Install it with Homebrew (brew install ffmpeg), or point PracticeMusic at your own copy."
	case goos == "linux":
		spec.Version, spec.Source = "", "https://ffmpeg.org/download.html"
		spec.Hint = "Install the ffmpeg package with your package manager, or point PracticeMusic at your own copy."
	default:
		spec.Version, spec.Source = "", "https://ffmpeg.org/download.html"
		spec.Hint = "Install ffmpeg yourself, then point PracticeMusic at it."
	}
	return spec
}

func engineSpec(goos, goarch string) Spec {
	spec := Spec{
		ID: Engine, Name: "Fast separation engine", Version: "0.1.8",
		Purpose: "stems.cpp splits songs into parts. It uses your graphics card through Vulkan or Metal when it can, and the processor otherwise.",
		Licence: "MIT, with the licences of its parts included", Source: "https://github.com/betweentwomidnights/stems.cpp",
		Warning: "This is a young project and the program files are not signed. PracticeMusic checks them against fixed checksums.",
		Layout:  LayoutFlat, Programs: []string{SplitProgram}, Probe: []string{SplitProgram, "--version"},
		Required: []string{exe(goos, SplitProgram)},
	}
	switch {
	case goos == "windows" && goarch == "amd64":
		spec.Files = pick("engineWindows")
	case goos == "linux" && goarch == "amd64":
		spec.Files = pick("engineLinux")
	case goos == "linux" && goarch == "arm64":
		spec.Files = pick("engineLinuxArm")
	case goos == "darwin":
		spec.Files = pick("engineMac")
	default:
		spec.Hint = "There is no build of the separation engine for this computer, so the built-in engine is used."
	}
	return spec
}

func modelSpec(id, key, name, purpose, licence, source, warning string) Spec {
	files := pick(key)
	return Spec{
		ID: id, Name: name, Version: "1.0", Purpose: purpose, Licence: licence, Source: source, Warning: warning,
		Files: files, Layout: LayoutSingle, Required: []string{files[0].Name},
	}
}

func Catalog(goos, goarch string) []Spec {
	return []Spec{
		ffmpegSpec(goos, goarch),
		engineSpec(goos, goarch),
		modelSpec(SixPart, "sixPartModel", "Six instrument model (fast engine)",
			"Splits a song into drums, bass, guitar, piano, vocals and everything else.",
			"MIT, as listed on the model page", "https://huggingface.co/thepatch/htdemucs-GGUF", ""),
		modelSpec(DrumSplit, "drumSplitModel", "Drum split model",
			"Splits the drums into kick, snare, toms, hi-hat, ride and crash.",
			"No licence is stated", "https://huggingface.co/thepatch/mdx23c-drumsep-GGUF",
			"No licence is stated for this model. Install it only if that is acceptable to you. It is never bundled with PracticeMusic."),
		modelSpec(Vocals, "vocalModel", "Better vocals model",
			"A larger model that separates the voice more cleanly than the six instrument model.",
			"MIT, as stated by its authors", "https://huggingface.co/thepatch/mel-band-roformer-kim-GGUF", ""),
	}
}
