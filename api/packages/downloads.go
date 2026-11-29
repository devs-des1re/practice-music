package packages

var downloads = map[string][]Download{
	"ffmpegWindows": {
		{Name: "ffmpeg-9.1-essentials_build.zip", URL: "https://github.com/GyanD/codexffmpeg/releases/download/9.1/ffmpeg-9.1-essentials_build.zip", Bytes: 119467219, SHA256: "b9bbbb3acece000cbeec994f856649354e52c773807841e78908374b24d658fd"},
	},
	"denoWindows": {
		{Name: "deno-x86_64-pc-windows-msvc.zip", URL: "https://github.com/denoland/deno/releases/download/v2.9.8/deno-x86_64-pc-windows-msvc.zip", Bytes: 42917472, SHA256: "cba84b26e0df5ae7f74fc66b86a95b866872a86292ebd84fa1e959927edd93bf"},
	},
	"denoLinux": {
		{Name: "deno-x86_64-unknown-linux-gnu.zip", URL: "https://github.com/denoland/deno/releases/download/v2.9.8/deno-x86_64-unknown-linux-gnu.zip", Bytes: 41963064, SHA256: "e890975bc2549807bbcc0b584ffafda72cc7c93349dd99c80483dd784f6c4609"},
	},
	"denoMacIntel": {
		{Name: "deno-x86_64-apple-darwin.zip", URL: "https://github.com/denoland/deno/releases/download/v2.9.8/deno-x86_64-apple-darwin.zip", Bytes: 42797031, SHA256: "4b2f5edd2639b7470f034238b321d7002d8dfb4726d8558f52c17afac370eb2c"},
	},
	"denoMacArm": {
		{Name: "deno-aarch64-apple-darwin.zip", URL: "https://github.com/denoland/deno/releases/download/v2.9.8/deno-aarch64-apple-darwin.zip", Bytes: 38770795, SHA256: "9f0bf660393da2eaff044cdc7444cb08c73f235849b61d224d825a194ce7c98e"},
	},
	"engineWindows": {
		{Name: "stems-v0.1.8-windows-x64-core.zip", URL: "https://github.com/betweentwomidnights/stems.cpp/releases/download/v0.1.8/stems-v0.1.8-windows-x64-core.zip", Bytes: 4531790, SHA256: "a45a40b5aa37df1000cd11c56cfa671ba5f6ff4ee4d368dc34e66926ec0c404b"},
		{Name: "stems-v0.1.8-windows-x64-vulkan.zip", URL: "https://github.com/betweentwomidnights/stems.cpp/releases/download/v0.1.8/stems-v0.1.8-windows-x64-vulkan.zip", Bytes: 12477416, SHA256: "8fa9bdf06ae807f77aa3177668431df0a997f4a72671099f3600d44149a862d8"},
	},
	"engineLinux": {
		{Name: "stems-v0.1.8-linux-x64-core.zip", URL: "https://github.com/betweentwomidnights/stems.cpp/releases/download/v0.1.8/stems-v0.1.8-linux-x64-core.zip", Bytes: 9025850, SHA256: "854776c06efb611fa55dcff40d107c4d85ccce0c4a106d7d55c183e6e2dc9d7f"},
		{Name: "stems-v0.1.8-linux-x64-vulkan.zip", URL: "https://github.com/betweentwomidnights/stems.cpp/releases/download/v0.1.8/stems-v0.1.8-linux-x64-vulkan.zip", Bytes: 10482892, SHA256: "9ce4371b8f9cc2e1120d2544c5adfd6545692ac4a69bfcb8dbf4942ca0cd4c88"},
	},
	"engineLinuxArm": {
		{Name: "stems-v0.1.8-linux-arm64-core.zip", URL: "https://github.com/betweentwomidnights/stems.cpp/releases/download/v0.1.8/stems-v0.1.8-linux-arm64-core.zip", Bytes: 5308885, SHA256: "b1c99bf505a4247a19a19cc6ba3ddcc4982ecde33f010d79d3289a6a374f60fd"},
		{Name: "stems-v0.1.8-linux-arm64-vulkan.zip", URL: "https://github.com/betweentwomidnights/stems.cpp/releases/download/v0.1.8/stems-v0.1.8-linux-arm64-vulkan.zip", Bytes: 10463457, SHA256: "338f26630eec990caf44e03d8c9d7298a8b59a498c345857abf066bb31ef4fbd"},
	},
	"engineMac": {
		{Name: "stems-v0.1.8-macos-universal.zip", URL: "https://github.com/betweentwomidnights/stems.cpp/releases/download/v0.1.8/stems-v0.1.8-macos-universal.zip", Bytes: 18082762, SHA256: "5f1a1c008690c1295958293c63898706351d502fea49004a977235a0f6c679a9"},
	},
	"sheetWindows": {
		{Name: "Audiveris-5.11.0-windowsConsole-x86_64.msi", URL: "https://github.com/Audiveris/audiveris/releases/download/5.11.0/Audiveris-5.11.0-windowsConsole-x86_64.msi", Bytes: 85062430, SHA256: "5f1b4e96a12c53c7da426814b76e599363c4181e291855996e0a6878dda95f71"},
	},
	"sixPartModel": {
		{Name: "htdemucs_6s-27M-v1.0-F16.gguf", URL: "https://huggingface.co/thepatch/htdemucs-GGUF/resolve/2108da44a1102a16b96046977fd4c079435a072c/htdemucs_6s-27M-v1.0-F16.gguf", Bytes: 74318816, SHA256: "37f766646feb272ab022d83f054f0d395f7326915b3edd72535adb7c432aba13"},
	},
	"drumSplitModel": {
		{Name: "mdx23c_drumsep-0.1B-v1.0-F32.gguf", URL: "https://huggingface.co/thepatch/mdx23c-drumsep-GGUF/resolve/5207fee9baa013128807f1eb298d9608c286d09d/mdx23c_drumsep-0.1B-v1.0-F32.gguf", Bytes: 437545920, SHA256: "0b6bce6ca5d52ae300e31f457e12595f11fbde81d5d2b65bb96813f6e0fd51dd"},
	},
	"vocalModel": {
		{Name: "mel_band_roformer_kim-0.2B-v1.0-F16.gguf", URL: "https://huggingface.co/thepatch/mel-band-roformer-kim-GGUF/resolve/c94578e0fc8b280270cdb47e7e4822d6c76e1331/mel_band_roformer_kim-0.2B-v1.0-F16.gguf", Bytes: 456987072, SHA256: "096e097b66367654c9b909979a55cf873a7a4d784f4599d4754ff420492ee139"},
	},
}
