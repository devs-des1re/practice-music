<div align="center">

<img src="assets/icon.png" alt="PracticeMusic logo" width="96" height="96" />

# PracticeMusic

**A practice workstation for drummers.**

Load your own songs, loop the tricky parts, slow them down, split them into instruments, play along with a click or an e-kit, and see how tightly you play. Everything runs on your computer.

[![License](https://img.shields.io/badge/license-MIT-555555.svg)](LICENSE)
[![Platforms](https://img.shields.io/badge/platforms-Windows%20%7C%20macOS%20%7C%20Linux-3d3d44.svg)](#install)
[![Status](https://img.shields.io/badge/status-early%20development-3d3d44.svg)](#status)
[![Built with Krate Native](https://img.shields.io/badge/built%20with-Krate%20Native-3d3d44.svg)](https://krate.js.org)
[![Go](https://img.shields.io/badge/Go-1.26-00ADD8.svg)](https://go.dev/)
[![Rust](https://img.shields.io/badge/Rust-stable-b7410e.svg)](https://www.rust-lang.org/)

</div>

The interface is built with [Krate Native](https://krate.js.org), the host layer is Go, and the audio runs in a separate Rust engine process, so a crash in audio never takes the window down.

## Contents

- [Highlights](#highlights)
- [Install](#install)
- [Your first practice session](#your-first-practice-session)
- [A tour](#a-tour)
- [Keyboard](#keyboard)
- [How it works](#how-it-works)
- [Build from source](#build-from-source)
- [Configuration](#configuration)
- [Bug reports and logs](#bug-reports-and-logs)
- [Status](#status)
- [Contributing](#contributing)
- [Credits](#credits)
- [License](#license)

## Highlights

- **Practice tools for real songs.** A library with tags and playlists, a waveform player with beat-snapped loops, saved sections, tempo and pitch control, and a click that follows the song on its own beat grid.
- **Split any song into instruments** on your computer: drums, bass, guitar, piano, vocals and the rest, with the drums optionally split further into kick, snare, toms, hi-hat, ride and crash. Parts play while they are still being made.
- **A real mixer.** A colour coded strip per source with EQ, compressor, live level meters, pan, mute, solo, a master limiter, and separate main and monitor mixes. Scenes bring a whole setup back.
- **Low latency audio.** About 6 ms from button to output on Windows through an engine with its own WASAPI backend.
- **E-kit support over MIDI.** Sampled drums with velocity layers, choke groups, your own sound files and per-pad settings.
- **Hands-free rules built from blocks.** Control the app with your kit, a footswitch or the keyboard without putting your sticks down. Optionally let your own AI model write the rules.
- **A drum trainer.** See early and late hits per drum, practise from charts you import or write, and let the speed rise as you improve.
- **A workspace you arrange yourself.** Drag, dock, resize and fold panels. The layout is remembered.
- **Private by default.** Nothing is uploaded. Nothing is downloaded until you press Install and confirm.

## Install

Each tagged release on [GitHub](https://github.com/devs-des1re/practice-music/releases) has an installer. Each one contains the app and the audio engine.

| System                                     | File         | Notes                                                  |
| ------------------------------------------ | ------------ | ------------------------------------------------------ |
| Windows 10 and 11, 64-bit                  | `-setup.exe` | Installs the WebView2 runtime if it is missing         |
| macOS 12 or later, Apple silicon and Intel | `.dmg`       | One universal app                                      |
| Debian, Ubuntu and similar, 64-bit         | `.deb`       | Needs WebKitGTK 4.1, for example Ubuntu 22.04 or later |
| Fedora and similar, 64-bit                 | `.rpm`       | Needs WebKitGTK 4.1                                    |

PracticeMusic is developed and tested on Windows. The macOS and Linux installers are built automatically and have not been tried on real machines, so treat them as experimental.

The installers are not signed. Windows may show a SmartScreen warning. macOS will refuse to open the app until you allow it under System Settings, Privacy and Security.

### Updates

When it starts, PracticeMusic asks GitHub for the newest release, pre-releases included. If there is a newer one, a message offers it. If GitHub cannot be reached, a message says the check failed. Nothing is downloaded until you press Update and confirm. The app then downloads the installer for your system, checks it against the SHA-256 that GitHub publishes for it, opens it and closes itself. You finish the steps in the installer.

The check protects against a damaged or swapped download, but the installers are not signed, so it trusts whoever can publish releases in this repository. Turn the check at startup off, or check by hand, under Settings, Updates.

## Your first practice session

1. **Add a folder of songs.** Open Settings, Library, press Add folder, then return to the workspace. Songs appear in the library. Press Import to add single files, or drop your own recordings in the folder.
2. **Load a song** by double-clicking it. The waveform appears. Press `Space` to play.
3. **Loop the hard part.** Press `S`, drag across the waveform, then press `L` to loop it. Save it as a section to come back to it.
4. **Slow it down.** Use `-` and `=` for speed, `[` and `]` for pitch. Press Click with song to hear the metronome on the song's own beat grid. If the grid is wrong, detect or fix it under Beat grid.
5. **Play over the band.** In the mixer, open Instruments, then press Separate this song. Press No drums to mute the drum parts and play them yourself.
6. **Measure yourself.** Open the trainer, press Start and play along. Calibrate once under Settings, Trainer if you have an e-kit.

## A tour

### Library and player

The library has search, tags, playlists, thumbnails, sortable columns, keyboard browsing and a right click menu. Pick several songs with `Ctrl` or `Shift` to add, move, edit or delete them together. Deleted song files go to the Recycle Bin on Windows or the Trash on macOS and Linux, so you can restore them. Loudness normalisation on import is optional.

The player has a time ruler, clickable section flags, loops that snap to beats or bars, and a count-in. The click can follow the loaded song through speed changes, loops and skips. You can type volume numbers instead of dragging.

### Metronome

Accents, subdivisions, polyrhythms, silent bars (play the click for some bars, then hold the time yourself), your own click sounds, tap tempo and a large display for playing along. It can collapse to a compact control bar.

### Mixer

Song, click, MIDI kit and four input channels, each with EQ, compressor, level meters, pan, mute, solo and a headphone monitor send. The level shows inside each fader. The Listen button sends a channel to your speakers. The master section has its own limiter, and an inspector holds the finer controls. Scenes restore routing, levels and metronome settings.

To hear a drum kit or instrument along with the music, choose its input device under Settings, Audio, choose which of its channels feed each mixer input in the same section, then press Listen on that input channel. Inputs start with Listen off so that a microphone cannot feed back through the speakers.

### Instruments

Open the Instruments view in the mixer to split the loaded song into drums, bass, guitar, piano, vocals and everything else. Each part then has its own fader, mute, solo and meter. No drums mutes the drums so you can play them, and Drums only lets you learn the part. Speed, pitch, loops and recording work as usual, and each song remembers its instrument mix.

There are two engines on your computer, and you can also rent a graphics card in the cloud (see [Cloud separation](#cloud-separation)). Install what you want under Settings, Packages, and choose which one to use and where it runs under Settings, Instruments. Your songs are only uploaded if you turn on cloud separation.

- **Fast engine** (stems.cpp). Uses your graphics card through Vulkan or Metal when it can, and the processor otherwise. It splits the song in pieces, starting where you are in the song, and the player uses each finished piece while the rest is still being made. Until a piece is ready you hear the original.
- **Built-in engine.** Runs on the processor only and needs about 4 GB of free memory for a short while at the start. It is the fallback when the fast engine is not installed.

With the fast engine you can also:

- **Split the drums** into kick, snare, toms, hi-hat, ride and crash, plus a "kit rest" part so that together they still sound like the original drums. It can be added later without splitting the rest of the song again. This is the slowest step, often longer than the song. The model for it has no stated licence.
- **Use cleaner vocals,** where a second, larger model separates the voice first.

Select songs in the library and choose Split into instruments to queue them. One song is split at a time. The queue is kept if you close the app and waits for you to resume it. After a split finishes, PracticeMusic remembers how fast this computer was and shows an estimate next time.

On one desktop with an AMD Radeon RX 7600, a 3 minute test song took about 40 seconds with the fast engine, and the first piece was ready after about 10 seconds. The built-in engine took about 3 minutes on the same computer. The test song was made from drum recordings and computer generated instruments, so your songs may differ.

- The separated parts take about 250 MB of disk space for a four minute song with six parts, and about twice that with split drums. Remove instruments in the same view deletes them.
- The result is not perfect. Parts can bleed into each other, and the piano is the weakest.

#### Cloud separation

On a slow laptop, songs can be split on a graphics card rented from [Modal](https://modal.com) instead. You pay Modal for the seconds it runs. Everything else works the same: the same progress bar, parts that play while the rest is being made, split drums and cleaner vocals.

1. Make a Modal account, then create an API token in Modal's settings, under API tokens.
2. In PracticeMusic, open Settings, Cloud separation, and enter the token ID and token secret.
3. Choose the graphics card, set a monthly limit if you want one, turn on Use the cloud and press Save. Test connection checks the token.

Four graphics cards are offered, each listed with its price a minute: T4, L4, A10 and L40S. The T4 is the cheapest a minute, but the L4 finishes about twice as fast, so each song costs less on the L4. The A10 is barely faster than the L4 and costs more, and the L40S has not been timed. Bigger cards such as the A100 and H100 are left out because they cost several times as much and barely speed up a model this small.

The engine choice Best available then uses the cloud first, and Modal cloud uses only the cloud. The first split sets up an app called `practicemusic` in your Modal account and pulls the cloud image there, so it takes longer than later ones. When a newer image is published for the same version, the next split pulls that one.

The song is cut into sections, and the cloud splits three sections at once so the graphics card is not left waiting. What the slowest split costs, measured with a 1 minute 55 second song, six parts with split drums and cleaner vocals:

| Card | Finished    | Cost (Modal prices on 2026-12-04) |
| ---- | ----------- | --------------------------------- |
| T4   | 213 seconds | about $0.054                      |
| L4   | 112 seconds | about $0.035                      |
| A10  | 107 seconds | about $0.041                      |

Starting the container adds 10 to 30 seconds. Six parts alone took 64 seconds on a T4 when sections were still split one at a time, and is quicker now. Settings shows what this month has cost so far, worked out from Modal's prices, and the price per minute of the card you chose. Modal's own bill is the final word.

- **Several songs** in the queue share one container. The next song is uploaded while the current one is still splitting, and the container stays up for 45 seconds after the last song in case you start another.
- **If the cloud cannot be used,** because the token is wrong, Modal is unreachable, the monthly limit is reached, the cloud image for this version cannot be found or the graphics card on Modal cannot be used, the song is split on this computer instead and a message says why. After a missing image, the rest of the queue goes straight to this computer until you save the cloud settings again.
- **Cancel** stops the split, and the container stops too when nothing else is queued. A container left behind by a crash stops by itself after 2 minutes without work, and the next start checks for leftovers.
- **Your song** is uploaded to a container in your own Modal account and deleted there after the split. Only the separated parts come back.
- **The token** ID and secret are typed into hidden fields and never shown again once saved. Both are kept the same way as AI model keys: encrypted by Windows for your user account, or in the Keychain on macOS and the desktop keyring on Linux. They are not put in backups or logs.

### Song packs

Split songs on your fastest computer and practise on any other. Select songs in the library, choose Export as a song pack, and copy the `.pmsong` file across. On the other computer, press Import and choose it. A pack holds each song file, its separated parts and instrument mix, its beat grid, its saved sections and its tags. Opening it needs no separation engine or models.

Songs from a pack are saved in a `Song packs` folder inside your first library folder. Packs are large, because the parts are stored as full quality audio: about 250 MB for a four minute song with six parts, and about twice that with split drums, before compression. Silent stretches compress well.

Playing separated parts holds them in memory. By calculation, a four minute song uses about 250 MB with six parts and about 500 MB with split drums. This has not been measured on a low memory laptop.

### Recording

Press Record in the top bar, play, then press it again. PracticeMusic records its main output: the song, the click, the drum sounds and any input you are listening to, after the master fader and limiter. Anything you only send to the monitor mix is not included, and a main fader at off records silence.

Each take is saved as a 16-bit WAV in a `Recordings` folder inside your first library folder. It joins the library tagged `recording`, so you can play it back, loop it and slow it down like any song. You can keep recording while you move between pages. A take cut short because the audio engine stopped or the app closed is still saved.

### Drums over MIDI

Connect your drum module by USB or MIDI, then open Settings, Drums. The Drums level, mute and meter are on the MIDI kit channel in the mixer.

1. Choose your module under MIDI input. Hit a drum and it appears in the hit monitor. The app remembers it and connects when it opens, and again if you switch the module on or plug it in later.
2. Pick a kit. MuldjordKit is not part of the app or the installer. Nothing is downloaded until you press Download and confirm. The download is about 346 MB and about 147 MB is kept.
3. If a drum plays the wrong pad, select the pad, press Learn and hit that drum.
4. Plug your headphones or speakers into the computer and turn the module's own volume down. If you also listen to the module on a line input, turn Listen off for that channel.

Each pad has its own sound, MIDI notes, volume, pan, pitch, sensitivity and choke group. A pad can play your own WAV, FLAC, OGG, MP3 or AIFF files, with or without a downloaded kit. Add several hits from soft to hard to get velocity layers. The Playing panel sets the velocity curve, the weakest hit that counts and how the hi-hat pedal behaves.

The engine reads the kit's recordings directly. It does not import other SFZ kits.

### Hands-free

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

#### Let your own AI model write the blocks

Add your own model under Settings, AI models. Choose the type, enter the model ID exactly as the server names it, and add an API key if the server needs one. Then, on the Hands-free page, press Write with AI, choose the model, say what you want in plain words, and it writes the rules.

| Type                 | Works with                               | Server address                                                              |
| -------------------- | ---------------------------------------- | --------------------------------------------------------------------------- |
| OpenAI compatible    | Servers with a chat completions endpoint | Leave empty for OpenAI, or enter yours, such as `http://localhost:11434/v1` |
| Anthropic compatible | Servers with a messages endpoint         | Leave empty for Anthropic, or enter yours                                   |

- **Nothing is added until you press Add.** The app turns the answer into blocks and shows what they will really do, worked out from the blocks and not from the model's description. If an answer uses a drum or action the app does not have, the app asks the model to fix it, up to twice.
- **Change it by asking.** Say what to change and press Write the blocks again. With your current rules shared, it can also change rules you already have. Ctrl+Z on the blocks undoes an addition.
- **What is sent:** your request, the names of your drums, actions and playlists, the open song's title, and your rules if you leave that switch on. File paths are not sent. It goes only to the server you chose, and that service may charge you.
- **Your API key** is encrypted by Windows for your user account. On macOS it is kept in the Keychain, and on Linux in your desktop keyring (such as GNOME Keyring or KWallet) through the Secret Service. If no keyring can be reached, the key is not saved. Keys saved unencrypted by an older version are moved into the keyring the next time PracticeMusic starts. It is not put in backups or logs, redirects to another server are refused, and changing the server address means entering the key again. Servers on the internet must use `https`.

This has been tested with a stand-in server that behaves like both types, not yet with a real model. How good the rules are depends on the model you choose.

### Drum trainer

Open Trainer in the top bar to see whether you are playing in time. Press `Space` to start and stop. When a hit arrives from your kit, the audio engine times it against where the click or song is as you hear it.

Calibrate once for your kit and headphones under Settings, Trainer: press Calibrate, listen to four clicks, then hit one pad on each of the next sixteen. This takes the delay of your equipment off every hit. It also takes off your own habit of playing early or late during the test, so stay relaxed. Wired headphones work far better than wireless ones.

- **My timing:** play anything to the click, or along to a song that has a beat grid. Each hit shows early or late on its drum's row, measured against beats, 8th notes, triplets or 16th notes.
- **A chart:** notes scroll towards a line, one row for each drum, and each is marked on time, early, late or missed, with extra hits shown too. Play it with the metronome after a one bar count-in, or along with the loaded song by choosing the song bar where the chart starts. Repeat any bars, leave drums out, and let the speed rise after a good pass.
- **How strict:** on time means within 45, 30 or 18 ms.

Results show your share of notes on time, how early or late you tend to play and how much you vary, for each drum, with a list of earlier practice. Hands-free rules can start the trainer and read your accuracy.

Get a chart in two ways:

- **Import** a MIDI file or a MusicXML file (`.musicxml`, `.xml` or `.mxl`), which MuseScore can export. Repeats, first and second endings and bar repeat signs are followed. Practice uses the first tempo, flams and other grace notes are not judged, and jumps such as D.S. or coda are not followed.
- **Write one** in the grid editor, with 8th, 16th, triplet and 32nd note grids and a time signature for each bar. It works with the mouse or the keyboard.

In a test with hits sent from the screen at fixed intervals, measured times varied by about 2 ms and did not drift. This was not measured with a real e-kit.

### Latency tools

Under Settings, Audio you can measure how long it takes from a button press to sound, stage by stage, and run a loopback measurement with a cable or a microphone next to the speaker. The Output mode setting offers shared, low-latency shared and exclusive modes on Windows.

### Settings, packages and backup

All setup lives in Settings, so the other pages only hold what you use while practising.

| Group    | Sections                              |
| -------- | ------------------------------------- |
| General  | Appearance, Updates                   |
| Sound    | Audio, Drums, Metronome, Mixer        |
| Practice | Player, Trainer, Instruments          |
| Library  | Library                               |
| Add-ons  | Packages, AI models, Cloud separation |
| System   | Backup, Logs, Audio engine, Reset     |

Messages appear at the bottom right. Passing ones leave by themselves, warnings stay a little longer, and errors and anything with a button stay until you act or close them. Resting the pointer on a message keeps it there.

The top bar holds Record, Hands-free, Trainer and, on the workspace, Layout, followed by the keyboard shortcut list and Settings. The Layout menu shows or hides the Library and Mixer panels and switches between the practice and mixing arrangements. The bar is also the title bar: drag it to move the window, double click it to maximise, and use the buttons at its right to minimise, maximise or close. On a small window the bar folds into a menu. Moving between pages fades, unless your system asks for reduced motion.

**Packages** lists everything PracticeMusic can use that is installed separately, what each one is for, which features need it, where it is, its size and its licence. A feature that is missing something can install it all at once.

Nothing is downloaded until you press Install and confirm. Each file is checked against a SHA-256 that is fixed in the app before it is used. For a computer without internet, download the files elsewhere and use Install from file. For ffmpeg you can also point PracticeMusic at your own copy.

| Package                                     | Used for                        | Installed by the app on |
| ------------------------------------------- | ------------------------------- | ----------------------- |
| ffmpeg and ffprobe                          | Song details, artwork, loudness | Windows                 |
| Fast separation engine (stems.cpp)          | Splitting songs quickly         | Windows, macOS, Linux   |
| Six instrument, drum split and vocal models | Splitting songs                 | Windows, macOS, Linux   |
| MuldjordKit                                 | Sampled drum kit                | Windows, macOS, Linux   |

Where the app cannot install a package, the page says how to get it. The macOS and Linux downloads have not been tried on real machines.

**Backup** (Settings, Backup) saves your settings, mixer, metronome, scenes, drum settings, your own drum sound files, your hands-free rules and your trainer charts into one `.zip` file. Songs, AI models and API keys are not included. Import it on this computer or another one. Sound files that are missing there are restored into the PracticeMusic config folder. Older `.json` settings exports can still be imported, and they leave your drum settings as they are.

## Keyboard

Press `?` or `F1` on any page to see its shortcuts. Shortcuts pause while you type or while a popup is open.

| Keys               | What they do                                                                  |
| ------------------ | ----------------------------------------------------------------------------- |
| `Space`, `Enter`   | Play or pause, stop                                                           |
| `S`, `L`, `X`      | Select a loop, loop on or off, clear the loop                                 |
| `-`, `=`, `[`, `]` | Slower, faster, pitch down, pitch up                                          |
| `M`, `T`, up, down | Start the click, tap the tempo, change the tempo                              |
| `Alt` and arrows   | Choose a mixer channel and change its level                                   |
| `J`, `/`, `Ctrl+O` | Go to the song list, search, import                                           |
| `Ctrl` or `Shift`  | Click songs to pick several, then add, move, edit or delete them together     |
| `Alt+1`, `Alt+2`   | Show or hide the library and the mixer                                        |
| `Alt+3` to `Alt+5` | Practice layout, mixing layout, reset the panels                              |
| `Ctrl+1`, `4`      | Workspace, Settings                                                           |
| `Ctrl+2`, `3`, `5` | Drum, audio and latency, and package settings                                 |
| `Ctrl+6`, `7`      | Hands-free, Trainer                                                           |
| `Space`            | On the trainer: start or stop                                                 |
| `Ctrl` and up/down | In Settings: previous or next section                                         |
| `Ctrl+Shift+H`     | Arm or disarm hands-free rules                                                |
| `Ctrl+Shift+.`     | Stop every hands-free rule that is running                                    |
| `Ctrl+Shift+R`     | Start or stop recording, also `F9`                                            |
| `Tab`              | Reach any other control, then press `Space` or `Enter`, or use the arrow keys |

## How it works

PracticeMusic is three programs that talk to each other. If the audio engine stops, the window stays up and starts it again.

```
  Window                 Krate Native, TypeScript UI
    |                    panels, pages and the Blockly rule editor
    |  host calls and live signals
    v
  Host                   Go
    |                    library, settings, packages, updates,
    |                    hands-free rules, the drum trainer, backups
    |  one JSON message per line over stdin and stdout
    v
  Audio engine           Rust
                         audio output, mixing, MIDI, drum sampling,
                         time stretching, stem separation, timing
```

The engine follows one rule: no allocation, locks or input and output inside the audio callback. Hits from your kit are timed inside the engine against the click or song position as you hear it, so the trainer and the hands-free rules are not limited by the speed of the window.

## Build from source

Requirements:

- Node.js LTS and npm
- Go (the build uses the Go 1.26.1 toolchain and downloads it automatically when needed)
- Rust stable
- Windows with the WebView2 runtime, macOS 12 or later with the Xcode command line tools, or Linux with WebKitGTK 4.1 and the ALSA development headers
- ffmpeg and ffprobe on your PATH for the media tests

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

## Configuration

The engine binary is located automatically. To use a specific build, set `PM_ENGINE_PATH`:

```sh
PM_ENGINE_PATH=/path/to/pm-engine npm run dev
```

Cloud features use the cloud image published with each release, `ghcr.io/devs-des1re/practicemusic:<version>`. It holds the audio engine, the separation runtime and its models. To try another one, set `PM_CLOUD_IMAGE` to an image reference or a Modal image ID (`im-...`). With a Modal token saved by the Modal CLI, this runs one real split of two songs, given in `PM_CLOUD_SONGS` separated as in `PATH`, and costs a few cents:

```sh
PM_CLOUD_IMAGE=im-... PM_CLOUD_SONGS="one.mp3:two.mp3" go test -tags modal -run TestRealModal ./api/cloud
```

Each release runs the same check against the cloud image it has just published, with two generated songs, when the repository has `MODAL_TOKEN_ID` and `MODAL_TOKEN_SECRET` secrets. Without them the check is skipped.

Settings are stored as JSON in the per-user config folder. Changes made in Settings save automatically. To keep a test run away from your real data, set `PM_CONFIG_DIR` to another folder.

## Bug reports and logs

If something goes wrong, PracticeMusic shows what happened and offers to send a report. Nothing is sent unless you press Send report. A report holds your note, the error and its stack trace, the page you were on, the app version and your operating system, plus recent log lines if you switch that on. Your user folder and any access tokens are removed first, and you can read the details before sending. File and song names can appear in an error message.

Reports go to a [Rustrak](https://rustrak.dev) server. Release builds take its address from the `RUSTRAK_DSN` repository variable when a version tag is built. A build without an address offers to copy the details instead. To try reports from a local run, put your DSN in `.env`:

```sh
RUSTRAK_DSN=
```

PracticeMusic keeps its own log in a `logs` folder inside its config folder, so you can see what happened after the app has closed. It holds startup and engine messages, errors from the screen, and the details of a crash from the last run. The files are limited to about 4 MB in total and old lines are dropped. Settings, Logs shows the latest lines and opens the folder. Logs stay on your computer, and file and song names can appear in them.

## Status

PracticeMusic is in early development. It is developed and tested on Windows.

Not yet tried on real equipment or machines: a real e-kit with hands-free rules or the trainer, the macOS and Linux builds, package downloads from their real servers on those systems, and AI models other than a local stand-in server. Reports from your setup are welcome.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Security issues are covered in [SECURITY.md](SECURITY.md).

## Credits

The optional drum recordings are [MuldjordKit](https://github.com/sfzinstruments/DrumGizmo.MuldjordKit) by Lars Muldjord (drumgizmo.org), SFZ edition by kinwie, licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). PracticeMusic mixes the microphone recordings of each hit into one stereo sound when it loads them.

Instrument separation uses HT Demucs by Meta. The built-in engine runs the six part ONNX conversion published by [StemSplitio](https://huggingface.co/StemSplitio/htdemucs-6s-onnx), listed there under the MIT license, with [tract](https://github.com/sonos/tract) by Sonos.

The fast engine is [stems.cpp](https://github.com/betweentwomidnights/stems.cpp) (MIT), with model files from [thepatch on Hugging Face](https://huggingface.co/thepatch): HT Demucs (MIT), Kim's Mel-Band RoFormer for cleaner vocals (MIT, as stated by its authors) and the aufr33 and jarredou MDX23C drum split model, for which no licence is stated. None of the engines or models are part of the app or the installer. Each one is downloaded only if you choose to.

The block editor is [Blockly](https://github.com/RaspberryPiFoundation/blockly) (Apache-2.0), drawn with PracticeMusic's own styles. Its licence is included with the app.

## License

[MIT](LICENSE)
