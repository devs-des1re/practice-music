<img src="assets/icon.png" alt="PracticeMusic logo" width="96" height="96" />

# PracticeMusic

![License](https://img.shields.io/badge/license-MIT-555555)
![Platforms](https://img.shields.io/badge/platforms-Windows%20%7C%20macOS%20%7C%20Linux-3d3d44)
![Status](https://img.shields.io/badge/status-early%20development-3d3d44)

A practice workstation for drummers. Download songs, loop the tricky parts, slow them down, play along with a click and mix everything out to your drum amp.

The interface is built with Krate Native, the host layer is Go, and the audio runs in a separate Rust engine process so a crash in audio never takes the window down.

## Planned features

- Browser pane with a yt-dlp powered downloader
- Library with tags, playlists and loudness normalisation
- Waveform player with beat-snapped loops, tempo and pitch control
- Drum removal and drums-only through stem separation
- Metronome with polyrhythms, silent bars and a separate output
- Mixer with per-channel EQ, compression, meters and a master limiter
- MIDI timing analysis for e-kits
- Footswitch and keyboard control, plus saved scenes
- Hands-free rules built from blocks
- A drum trainer with charts
- Right-click menus on the timeline, mixer channels, metronome, songs and text boxes

## Current state

In place so far:

- App shell, settings and audio device pickers, with a supervised audio engine process
- Low-latency audio output on Windows (about 6 ms from button to output) and a metronome with sample-accurate clicks
- Library with search, tags, playlists, thumbnails and optional loudness normalisation
- Downloader built on yt-dlp with a queue, progress, retry and cancel
- Browser pane that sends the current page to the downloader
- Waveform player with beat-snapped loops, tempo and pitch control, and saved sections
- A metronome click that follows the loaded song on its own beat grid, through speed changes, loops and skips
- Mixer with song, click and input channels, EQ, compressor, meters, a master limiter, and separate main and monitor mixes
- Metronome with accents, subdivisions, polyrhythms, silent bars, custom sounds and a large beat display
- Scenes that restore routing, levels and metronome settings, and a backup that includes drum settings and your own drum sounds
- One workstation workspace where every panel can be dragged by its header, docked against another panel's edge, resized with the dividers and collapsed to a header bar or a side rail; the layout is remembered, and the Layout menu switches between a practice and a mixing arrangement
- Transport bar with play, stop, previous and next song, loop, a time and bar display, and speed, pitch and volume sliders, above a waveform timeline with a time ruler and clickable section flags
- Console style mixer with a colour coded channel strip per source, a live level inside each fader with peak readouts, a Listen button that sends a channel to your speakers, pan, mute, solo, a headphone monitor send, a master section with its own limiter, and an adjustable inspector for EQ, compressor and routing
- Metronome that can collapse into a compact control bar or switch to a large display for playing along
- Library table with sortable columns, a playlist and tag rail, keyboard browsing and a right click menu for song actions
- Keyboard shortcuts on every page (press ? in the app for the list for that page) and tooltips on every control
- Volume numbers you can type into, and imports that join the playlist you have open
- A check for new releases on GitHub that can download and open the installer
- Recording of the app's main output straight into the library
- Songs split into instruments on your computer, with the drums optionally split into kit pieces, playing while they are made
- Several songs selected at once for adding, moving between playlists, editing and deleting
- Deleted song files go to the Recycle Bin on Windows or the Trash on macOS and Linux, so you can restore them
- Hands-free rules built from blocks, triggered by your kit, a footswitch, the keyboard or the song, which your own AI model can write for you
- A drum trainer that shows early and late hits, scores charts from MIDI, MusicXML or its own grid editor, and has an experimental reader for pictures of sheet music
- Sampled drums played from an e-kit over MIDI, with velocity layers, choking, your own sound files, per-pad settings, a hit monitor and a Drums mixer channel

## Requirements

- Node.js LTS and npm
- Go (the build uses the Go 1.26.1 toolchain and downloads it automatically when needed)
- Rust stable
- Windows with the WebView2 runtime, macOS 12 or later with the Xcode command line tools, or Linux with WebKitGTK 4.1 and the ALSA development headers

## Install

Each tagged release has these installers attached. Each one contains the app and the audio engine.

| System                                     | File         | Notes                                                  |
| ------------------------------------------ | ------------ | ------------------------------------------------------ |
| Windows 10 and 11, 64-bit                  | `-setup.exe` | Installs the WebView2 runtime if it is missing         |
| macOS 12 or later, Apple silicon and Intel | `.dmg`       | One universal app                                      |
| Debian, Ubuntu and similar, 64-bit         | `.deb`       | Needs WebKitGTK 4.1, for example Ubuntu 22.04 or later |
| Fedora and similar, 64-bit                 | `.rpm`       | Needs WebKitGTK 4.1                                    |

PracticeMusic is developed and tested on Windows. The macOS and Linux installers are built automatically and have not been tried on real machines yet, so treat them as experimental.

The installers are not signed. Windows may show a SmartScreen warning. macOS will refuse to open the app until you allow it under System Settings, Privacy and Security.

Downloading songs also needs ffmpeg, yt-dlp and, for YouTube, Deno. Settings, Packages installs them for you on Windows.

## Finding your way around

The top bar holds Record, Hands-free, Trainer and, on the workspace, Layout, followed by the keyboard shortcut list and Settings. On a small window it folds into a menu.

All setup lives in Settings, so the other pages only hold what you use while practising.

| Group    | Sections                          |
| -------- | --------------------------------- |
| General  | Appearance, Updates               |
| Sound    | Audio, Drums, Metronome, Mixer    |
| Practice | Player, Trainer, Instruments      |
| Library  | Library, Downloads                |
| Add-ons  | Packages, AI models               |
| System   | Backup, Logs, Audio engine, Reset |

Messages appear at the bottom right. Passing ones leave by themselves, warnings stay a little longer, and errors and anything with a button stay until you act or close them. Resting the pointer on a message keeps it there.

## Packages

Open Settings, Packages to see everything PracticeMusic can use that is installed separately, what each one is for, which features need it, where it is, its size and its licence. A feature that is missing something can install it all at once.

Nothing is downloaded until you press Install and confirm. Each file is checked against a SHA-256 that is fixed in the app before it is used, except yt-dlp, which is checked against the checksum list its publisher releases with it. For a computer without internet, download the files elsewhere and use Install from file. For ffmpeg, yt-dlp, Deno and the sheet music reader you can also point PracticeMusic at your own copy.

| Package                                     | Used for                          | Installed by the app on |
| ------------------------------------------- | --------------------------------- | ----------------------- |
| ffmpeg and ffprobe                          | Downloads, song details, loudness | Windows                 |
| yt-dlp                                      | Downloading songs                 | Windows, macOS, Linux   |
| Deno                                        | YouTube downloads                 | Windows, macOS, Linux   |
| Fast separation engine (stems.cpp)          | Splitting songs quickly           | Windows, macOS, Linux   |
| Six instrument, drum split and vocal models | Splitting songs                   | Windows, macOS, Linux   |
| MuldjordKit                                 | Sampled drum kit                  | Windows, macOS, Linux   |
| Audiveris                                   | Reading sheet music pictures      | Windows                 |

Where the app cannot install a package, the page says how to get it. The macOS and Linux downloads have not been tried on real machines.

## Updates

When it starts, PracticeMusic asks GitHub for the newest release, pre-releases included. If there is a newer one, a message offers it. Nothing is downloaded until you press Update and confirm. The app then downloads the installer for your system, checks it against the SHA-256 that GitHub publishes for it, opens it and closes itself. You finish the steps in the installer.

The check protects against a damaged or swapped download, but the installers are not signed, so it trusts whoever can publish releases in this repository. Turn the check at startup off, or check by hand, under Settings, Updates. On a system with no matching installer the message links to the release page.

## Bug reports

If something goes wrong, PracticeMusic shows what happened and offers to send a report. Nothing is sent unless you press Send report. A report holds your note, the error and its stack trace, the page you were on, the app version and your operating system, plus recent log lines if you switch that on. Your user folder and any access tokens are removed first, and you can read the details before sending. File and song names can appear in an error message.

Reports go to a [Rustrak](https://rustrak.dev) server. Release builds take its address from the `RUSTRAK_DSN` repository variable when a version tag is built. A build without an address offers to copy the details instead. To try reports from a local run, put your DSN in `.env`:

```sh
RUSTRAK_DSN=
```

## Logs

PracticeMusic keeps its own log in a `logs` folder inside its config folder, so you can see what happened after the app has closed. It holds startup and engine messages, errors from the screen, and the details of a crash from the last run. The files are limited to about 4 MB in total and old lines are dropped. Settings, Logs shows the latest lines and opens the folder.

Logs stay on your computer. A bug report includes the last lines only if you switch that on, with your user folder and access tokens removed. File and song names can appear in them.

## Getting started

```sh
npm install
npm run build:engine
npm run dev
```

Run the checks the same way CI does:

```sh
npm run typecheck
npm run lint
npm test
```

Build the app:

```sh
npm run build
```

Build the installers for the system you are on: NSIS on Windows (needs NSIS on your PATH), a `.dmg` on macOS, and a `.deb` and `.rpm` on Linux. CI builds all of them on every push and keeps them as workflow artifacts.

```sh
npm run package
```

## Instruments

Open the Instruments view in the mixer to split the loaded song into drums, bass, guitar, piano, vocals and everything else. Each part then has its own fader, mute, solo and meter. No drums mutes the drums so you can play them, and Drums only lets you learn the part. Speed, pitch, loops and recording work as usual, and each song remembers its instrument mix.

There are two engines. Install what you want under Settings, Packages, and choose which one to use and where it runs under Settings, Instruments. Your songs are never uploaded.

- **Fast engine** (stems.cpp). Uses your graphics card through Vulkan or Metal when it can, and the processor otherwise. It splits the song in pieces, starting where you are in the song, and the player uses each finished piece while the rest is still being made. Until a piece is ready you hear the original.
- **Built-in engine.** Runs on the processor only and needs about 4 GB of free memory for a short while at the start. It is the fallback when the fast engine is not installed.

With the fast engine you can also:

- **Split the drums** into kick, snare, toms, hi-hat, ride and crash, plus a "kit rest" part so that together they still sound like the original drums. It can be added later without splitting the rest of the song again. This is the slowest step, often longer than the song. The model for it has no stated licence.
- **Use cleaner vocals,** where a second, larger model separates the voice first.

Select songs in the library and choose Split into instruments to queue them. One song is split at a time. The queue is kept if you close the app and waits for you to resume it. After a split finishes, PracticeMusic remembers how fast this computer was and shows an estimate next time.

On one desktop with an AMD Radeon RX 7600, a 3 minute test song took about 40 seconds with the fast engine, and the first piece was ready after about 10 seconds. The built-in engine took about 3 minutes on the same computer. The test song was made from drum recordings and computer generated instruments, so your songs may differ.

- The separated parts take about 250 MB of disk space for a four minute song with six parts, and about twice that with split drums. Remove instruments in the same view deletes them.
- The result is not perfect. Parts can bleed into each other, and the piano is the weakest.

It has been tried on Windows. The macOS and Linux builds have not been tested on real machines.

## Song packs

Split songs on your fastest computer and practise on any other. Select songs in the library, choose Export as a song pack, and copy the `.pmsong` file across. On the other computer, press Import and choose it. A pack holds each song file, its separated parts and instrument mix, its beat grid, its saved sections and its tags. Opening it needs no separation engine or models.

Songs from a pack are saved in a `Song packs` folder inside your first library folder. Packs are large, because the parts are stored as full quality audio: about 250 MB for a four minute song with six parts, and about twice that with split drums, before compression. Silent stretches compress well.

Playing separated parts holds them in memory. By calculation, a four minute song uses about 250 MB with six parts and about 500 MB with split drums. This has not been measured on a low memory laptop.

## Recording

Press Record in the top bar, play, then press it again. PracticeMusic records its main output: the song, the click, the drum sounds and any input you are listening to, after the master fader and limiter. Anything you only send to the monitor mix is not included, and a main fader at off records silence.

Each take is saved as a 16-bit WAV in a `Recordings` folder inside your first library folder. It joins the library tagged `recording`, so you can play it back, loop it and slow it down like any song. You can keep recording while you move between pages. A take cut short because the audio engine stopped or the app closed is still saved.

## Keyboard

Press `?` or `F1` on any page to see its shortcuts. Shortcuts pause while you type or while a popup is open.

| Keys               | What they do                                                                  |
| ------------------ | ----------------------------------------------------------------------------- |
| `Space`, `Enter`   | Play or pause, stop                                                           |
| `M`, `T`, up, down | Start the click, tap the tempo, change the tempo                              |
| `Alt` and arrows   | Choose a mixer channel and change its level                                   |
| `J`, `/`, `Ctrl+O` | Go to the song list, search, import                                           |
| `Ctrl` or `Shift`  | Click songs to pick several, then add, move, edit or delete them together     |
| `Ctrl+1`, `4`      | Workspace, Settings                                                           |
| `Ctrl+2`, `3`, `5` | Drum, audio and latency, and package settings                                 |
| `Ctrl+6`, `7`      | Hands-free, Trainer                                                           |
| `Space`            | On the trainer: start or stop                                                 |
| `Ctrl` and up/down | In Settings: previous or next section                                         |
| `Ctrl+Shift+H`     | Arm or disarm hands-free rules                                                |
| `Ctrl+Shift+.`     | Stop every hands-free rule that is running                                    |
| `Ctrl+Shift+R`     | Start or stop recording, also `F9`                                            |
| `Tab`              | Reach any other control, then press `Space` or `Enter`, or use the arrow keys |

## Drums over MIDI

Connect your drum module by USB or MIDI, then open Settings, Drums. The Drums level, mute and meter are on the MIDI kit channel in the mixer.

1. Choose your module under MIDI input. Hit a drum and it appears in the hit monitor. The app remembers it and connects when it opens, and again if you switch the module on or plug it in later.
2. Pick a kit. MuldjordKit is not part of the app or the installer. Nothing is downloaded until you press Download and confirm. The download is about 346 MB and about 147 MB is kept.
3. If a drum plays the wrong pad, select the pad, press Learn and hit that drum.
4. Plug your headphones or speakers into the computer and turn the module's own volume down. If you also listen to the module on a line input, turn Listen off for that channel.

Each pad has its own sound, MIDI notes, volume, pan, pitch, sensitivity and choke group. A pad can play your own WAV, FLAC, OGG, MP3 or AIFF files, with or without a downloaded kit. Add several hits from soft to hard to get velocity layers. The Playing panel sets the velocity curve, the weakest hit that counts and how the hi-hat pedal behaves.

The engine reads the kit's recordings directly. It does not import other SFZ kits.

## Hands-free

Open Hands-free in the top bar to build your own rules from blocks, so you can control the app without putting your sticks down. A rule says when to act, what must be true, and what to do. Switch Armed on that page, or press `Ctrl+Shift+H` anywhere, to arm your rules. A green dot beside Hands-free in the top bar shows that they are armed. Stop all, or `Ctrl+Shift+.`, stops every rule that is running.

Press Add example for a rule that starts the song on the next bar after three kicks and then any other drum, but only while the song is stopped. Change the numbers, drums and actions to suit you.

- **When:** a drum pattern, something happening to the song (start, pause, loop, beat, bar, section and more), no hits for a while, a timer, a keyboard or footswitch key, the hi-hat pedal or a cymbal choke.
- **Drum steps:** choose pads or MIDI notes, either of two, anything except, and how hard. Set how many times, how close together, optional steps, drums hit together, flams, quiet before and after, and a time limit for the whole pattern in milliseconds or beats.
- **Do:** control the song, loops, sections, speed, pitch, the metronome, the mixer, instruments, scenes and recording, show a message, play a cue sound or press an app shortcut.
- **Logic:** if and otherwise, repeats, waits for time, beats, bars or a hit, steps that run at the same time, variables, maths, comparisons, random numbers and blocks of your own.
- **Each rule** can apply to every song, one song or one playlist, with a priority, a rest time and a choice of what happens if it is still running. You can let it work while disarmed.

You do not have to build a pattern by hand. Press Record a pattern, play it, press Stop recording, then loosen or tighten each step. Try on that playing shows what your rules would have done with it, without doing anything. Each rule also says how far it got and why it did not start. Test without your kit hits a pad from the screen, and these hits really do run your rules while armed.

Song and instrument changes set to the next beat or next bar of a playing song are timed by the audio engine, so they land exactly there. When only the metronome is running, they follow its beats less precisely.

Rules cannot delete anything, and shortcuts that delete, reset, import, export, download or update are not offered to them. Limits stop a rule that loops or fires without end. Rules are saved as data and are never run as code. Export and Import move them between computers, and they are part of the backup.

### Let your own AI model write the blocks

Add your own model under Settings, AI models. Choose the type, enter the model ID exactly as the server names it, and add an API key if the server needs one. Then, on the Hands-free page, press Write with AI, choose the model, say what you want in plain words, and it writes the rules.

| Type                 | Works with                               | Server address                                                              |
| -------------------- | ---------------------------------------- | --------------------------------------------------------------------------- |
| OpenAI compatible    | Servers with a chat completions endpoint | Leave empty for OpenAI, or enter yours, such as `http://localhost:11434/v1` |
| Anthropic compatible | Servers with a messages endpoint         | Leave empty for Anthropic, or enter yours                                   |

- **Nothing is added until you press Add.** The app turns the answer into blocks and shows what they will really do, worked out from the blocks and not from the model's description. If an answer uses a drum or action the app does not have, the app asks the model to fix it, up to twice.
- **Change it by asking.** Say what to change and press Write the blocks again. With your current rules shared, it can also change rules you already have. Ctrl+Z on the blocks undoes an addition.
- **What is sent:** your request, the names of your drums, actions and playlists, the open song's title, and your rules if you leave that switch on. File paths are not sent. It goes only to the server you chose, and that service may charge you.
- **Your API key** is encrypted by Windows for your user account. On macOS and Linux it is kept unencrypted in a file only your user account can read. It is not put in backups or logs, redirects to another server are refused, and changing the server address means entering the key again. Servers on the internet must use `https`.

This has been tested with a stand-in server that behaves like both types, not yet with a real model. How good the rules are depends on the model you choose.

## Drum trainer

Open Trainer in the top bar to see whether you are playing in time. Press `Space` to start and stop. When a hit arrives from your kit, the audio engine times it against where the click or song is as you hear it.

Calibrate once for your kit and headphones under Settings, Trainer: press Calibrate, listen to four clicks, then hit one pad on each of the next sixteen. This takes the delay of your equipment off every hit. It also takes off your own habit of playing early or late during the test, so stay relaxed. Wired headphones work far better than wireless ones.

- **My timing:** play anything to the click, or along to a song that has a beat grid. Each hit shows early or late on its drum's row, measured against beats, 8th notes, triplets or 16th notes.
- **A chart:** notes scroll towards a line, one row for each drum, and each is marked on time, early, late or missed, with extra hits shown too. Play it with the metronome after a one bar count-in, or along with the loaded song by choosing the song bar where the chart starts. Repeat any bars, leave drums out, and let the speed rise after a good pass.
- **How strict:** on time means within 45, 30 or 18 ms.

Results show your share of notes on time, how early or late you tend to play and how much you vary, for each drum, with a list of earlier practice. Hands-free rules can start the trainer and read your accuracy.

Get a chart in three ways:

- **Import** a MIDI file or a MusicXML file (`.musicxml`, `.xml` or `.mxl`), which MuseScore can export. Repeats, first and second endings and bar repeat signs are followed. Practice uses the first tempo, flams and other grace notes are not judged, and jumps such as D.S. or coda are not followed.
- **Write one** in the grid editor, with 8th, 16th, triplet and 32nd note grids and a time signature for each bar. It works with the mouse or the keyboard.
- **Read a picture** (experimental): with the sheet music reader installed from Settings, Packages, turn a picture or PDF of printed drum music into a chart. It opens in the editor so you can check it. A two bar sheet drawn by computer was read without mistakes, including a tilted and faded copy. Without a drum clef at the start of the line, nothing was read. Photographs of real pages, handwriting and other notation styles have not been tested, and the reader's support for drum notation is limited.

In a test with hits sent from the screen at fixed intervals, measured times varied by about 2 ms and did not drift. This was not measured with a real e-kit.

## Backup

Settings, Backup saves your settings, mixer, metronome, scenes, drum settings, your own drum sound files, your hands-free rules and your trainer charts into one `.zip` file. Songs, AI models and API keys are not included. Import it on this computer or another one. Sound files that are missing there are restored into the PracticeMusic config folder. Older `.json` settings exports can still be imported, and they leave your drum settings as they are.

## Configuration

The engine binary is located automatically. To use a specific build, set `PM_ENGINE_PATH`:

```sh
PM_ENGINE_PATH=/path/to/pm-engine npm run dev
```

To hear a drum kit or instrument along with the music, choose its input device under Settings, Audio, choose which of its channels feed each mixer input in the same section, then press Listen on that input channel. Inputs start with Listen off so that a microphone cannot feed back through the speakers.

Settings are stored as JSON in the per-user config folder. Changes made in Settings save automatically. Latency measurement is under Settings, Audio, and your own metronome click sounds are under Settings, Metronome.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Security issues are covered in [SECURITY.md](SECURITY.md).

## Credits

The optional drum recordings are [MuldjordKit](https://github.com/sfzinstruments/DrumGizmo.MuldjordKit) by Lars Muldjord (drumgizmo.org), SFZ edition by kinwie, licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). PracticeMusic mixes the microphone recordings of each hit into one stereo sound when it loads them.

Instrument separation uses HT Demucs by Meta. The built-in engine runs the six part ONNX conversion published by [StemSplitio](https://huggingface.co/StemSplitio/htdemucs-6s-onnx), listed there under the MIT license, with [tract](https://github.com/sonos/tract) by Sonos.

The fast engine is [stems.cpp](https://github.com/betweentwomidnights/stems.cpp) (MIT), with model files from [thepatch on Hugging Face](https://huggingface.co/thepatch): HT Demucs (MIT), Kim's Mel-Band RoFormer for cleaner vocals (MIT, as stated by its authors) and the aufr33 and jarredou MDX23C drum split model, for which no licence is stated. None of the engines or models are part of the app or the installer. Each one is downloaded only if you choose to.

The experimental picture reader uses [Audiveris](https://github.com/Audiveris/audiveris) (AGPL-3.0), a separate program that is not part of the app or the installer.

The block editor is [Blockly](https://github.com/RaspberryPiFoundation/blockly) (Apache-2.0), drawn with PracticeMusic's own styles. Its licence is included with the app.

## License

MIT
