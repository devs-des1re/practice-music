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
	LayoutInstaller
)

const (
	FFmpeg       = "ffmpeg"
	YtDlp        = "yt-dlp"
	Deno         = "deno"
	Engine       = "separator"
	SixPart      = "model-six"
	DrumSplit    = "model-drumsplit"
	Vocals       = "model-vocals"
	SheetReader  = "sheet-reader"
	SplitProgram = "stems-split"
	SheetProgram = "Audiveris"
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
		Purpose: "Reads and converts audio and video. Needed to download songs, read song details and even out loudness.",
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

func denoSpec(goos, goarch string) Spec {
	spec := Spec{
		ID: Deno, Name: "Deno", Version: "2.9.8",
		Purpose: "yt-dlp uses it to run the JavaScript that YouTube needs before a video can be downloaded.",
		Licence: "MIT", Source: "https://github.com/denoland/deno",
		Layout: LayoutPick, Programs: []string{"deno"}, Probe: []string{"deno", "--version"},
		Keep: []string{exe(goos, "deno")}, Required: []string{exe(goos, "deno")},
	}
	switch goos + "/" + goarch {
	case "windows/amd64", "windows/arm64":
		spec.Files = pick("denoWindows")
	case "linux/amd64":
		spec.Files = pick("denoLinux")
	case "darwin/amd64":
		spec.Files = pick("denoMacIntel")
	case "darwin/arm64":
		spec.Files = pick("denoMacArm")
	default:
		spec.Hint = "Install Deno yourself, then point PracticeMusic at it."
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

func sheetSpec(goos, goarch string) Spec {
	spec := Spec{
		ID: SheetReader, Name: "Sheet music reader (Audiveris)", Version: "5.11.0",
		Purpose: "Reads a picture or PDF of sheet music for the drum trainer. Drum notation support is limited, so check the result.",
		Licence: "AGPL version 3", Source: "https://github.com/Audiveris/audiveris",
		Layout: LayoutInstaller, Programs: []string{SheetProgram},
	}
	if goos == "windows" && goarch == "amd64" {
		spec.Files = pick("sheetWindows")
		spec.Required = []string{"Audiveris.exe"}
	} else {
		spec.Version = ""
		spec.Hint = "Install Audiveris yourself from its releases page, then point PracticeMusic at the program."
	}
	return spec
}

func ytdlpSpec() Spec {
	return Spec{
		ID: YtDlp, Name: "yt-dlp", Purpose: "Downloads songs from video sites.", Licence: "Unlicense",
		Source: "https://github.com/yt-dlp/yt-dlp", Programs: []string{YtDlp},
		Hint: "PracticeMusic installs the newest release from its own publisher.",
	}
}

func Catalog(goos, goarch string) []Spec {
	return []Spec{
		ffmpegSpec(goos, goarch),
		ytdlpSpec(),
		denoSpec(goos, goarch),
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
		sheetSpec(goos, goarch),
	}
}
