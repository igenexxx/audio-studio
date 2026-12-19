# Audio Studio (`audio-studio`)

Pure-Go (`CGO_ENABLED=0`, zero external dependencies) **96 kHz acoustic spectrum analyzer, ultrasonic detector, anomaly recorder, and on-device INT8 ML acoustics lab** for **M5Stack CardputerZero** (`320×170` LCD, Everest ES8389 Hi-Fi audio codec, PipeWire & direct ALSA).

> **Deep-Dive Theory, Interactive DSP/ML Labs & Glossary**: Open [`../learning-portal/`](../learning-portal/) (`Audio Studio` section).

---

## Features

### Simple Mode (Default — 5 Clean Screens)
1. **Listen & Classify**: Real-time waveform ribbon, RMS/Peak dBFS meter, live **`SoundNet-2D`** (28 sound classes + 5 coarse categories + 32D custom sound matching), 1-click `.wav` recording (`4 REC/STOP`), playback (`5 PLAY` / `SNAP`), and 1-click 32D Few-Shot enrollment (`6 ENRL`).
2. **Spectrum Waterfall**: Live 64-column spectrum + 2D scrolling spectrogram waterfall (`LOG` / `LIN` / `MEL`) with **bar-by-bar numeric cursor** (`Z/C` ±1 bar, `F/X` ±4 bars) reading exact `Hz`, live `dB`, and Peak-Hold `MAX dB` for every column. Press **`6`** to cycle `48 kHz` → `96 kHz US` → **`30–500 Hz` High-Res Zoom** (`2 kHz` FFT), and **`7 FREZ`** to freeze and auto-snap the cursor to the strongest peak bar for inspection.
3. **Anomaly Watch**: Dual-engine anomaly monitoring fusing online **`BandBaseline`** (Welford + EWMA with Burst-Freeze) and **`AnomalyAE-2D`** (DCASE convolutional autoencoder with 32-band fault heatmap). Press **`4 LERN`** to calibrate 5s room/machine baseline; when **`5 ARMD`** is enabled, confirmed anomalies automatically capture a **2s pre-trigger + 3s post-trigger `.wav`** clip from a bounded RAM ring buffer.
4. **My Recordings**: Browse clips in `~/audio-studio/recordings/`. Press **`Enter` / `4 OPEN`** on any `.wav` file to open its **Waveform & Audio Player** showing the amplitude waveform, recording date/time, duration, live playback playhead (`4 PLAY / STOP`), offline DSP+ML `5 INFO`, and `7 DEL` (deleting a `.wav` keeps any independent 32D profiles intact).
5. **Settings**: Toggle `Expert Mode`, `Sample Rate` (`16 / 48 / 96 kHz`), `Mic Channel` (`auto / right / left / mix`), ES8389 hardware `PGA Gain` (`0..+42 dB`), `Hardware ALC`, `Anomaly Auto-Rec`, opt-in `MCP Server (--mcp)`, and global `Script Triggers` pause switch.

### Expert Mode (`EXP` — +5 Engineering Labs)
6. **Belt Tuner (3D)**: Precision **3D-printer GT2 belt tension analyzer** (`2 kHz / 1024-pt` high-res FFT = `1.95 Hz/bin` + log-parabolic `±0.2 Hz` peak refinement + sub-harmonic overtone rejection). Auto-locks plucked belt frequency in large digital **Hz** + **dB** + **5-pluck Median** + `TIGHTEN / OK / LOOSEN` advice against presets (`K1C/Voron 110 Hz`, `CoreXY 95 Hz`, `Prusa 85 Hz`, `140 Hz`, `Z/C` ±1 Hz) and **CoreXY Belt A vs Belt B** comparison (`5 A/B`).
7. **Sound Match & Scripts (v2 + Offline KWS)**: The single hub for 32D Few-Shot custom sounds (`[32D]`), multi-frame `2.5 s` temporal patterns (`[SEQ]` Subsequence DTW for double-claps/melodies), and offline voice keywords (`[KWS]` via `KWSNet-2D` `.czml` Domain `9`, 16 built-in Speech Commands + custom 32D spoken wake-words in any language). Includes 3-second **Background Contrast** room noise calibration (`BG:ON`), **Auto-Threshold** calibration (`Enter` on `Min Match`), script browser/QWERTY path editor (`4 FILES` / `5 TYPE`), `6 TEST`, and launch-only logs (`6 LOGS` → `~/audio-studio/trigger_log.jsonl`).
8. **Oscilloscope & Tuner**: Rising zero-crossing triggered oscilloscope (`1x/2x/4x` zoom) + **YIN** chromatic pitch tuner (`50 Hz – 4000 Hz`, note/octave/cents meter, clarity, Crest Factor, THD %).
9. **Ultrasonic & Signals (`96 kHz` — 3 Labs: `SCAN | DOPPLER | HEAR`)**: Press **`6 MODE`** or **`Tab`** to switch between:
   - **`SCAN`**: Direct ALSA `hw:1,0` `18–48 kHz` zoom + Goertzel DTMF, `50/60 Hz` mains hum, and T3 smoke alarm decoders.
   - **`DOPPLER`**: Active ultrasonic Doppler radar (`19.5 kHz` default / `18.5–21.5 kHz`) using clock-locked `96 kHz` full-duplex (`arecord` + `aplay hw:1,0`), I/Q baseband demodulation, and `-250..+250 Hz` spectrum classifying `APPROACH / RECEDE / WAVE / STILL` with velocity in `m/s`.
   - **`HEAR`**: Real-time **Heterodyne Ultrasound Hearing Aid** translating `18–48 kHz` (`Z/C` tunes `f_LO`, `F/X` boost `1x..16x`) down into audible `0–4.5 kHz` for hearing coil whine, air leaks, repellers, and bats.
10. **Tone & Sweep Gen**: Half-Duplex safe speaker test generator (`Sine`, `Square`, `White`, `Pink`, `Log-Chirp`; ear-safe capped `<= 70%` amplitude) that automatically mutes anomaly triggers while playing.

---

## Controls

| Key | Action |
| --- | --- |
| `F` / `X` (Up / Down) | Navigate menus / adjust scope gain or generator level |
| `Z` / `C` (Left / Right) | Move frequency cursor / change setting / adjust tone frequency |
| `Enter` | Open selected item or trigger primary action |
| `Esc` | Step back to Home Menu (on Home: Exit confirmation) |
| `4` `5` `6` `7` `8` | Labeled bottom softkeys aligned with physical keys `4..8` |
| `H` | Open Context-Aware Help for the active screen (`Z/C` flips overflow pages, cyan = `4..8` softkeys, amber = hotkeys) |
| `R` | *(SIM mode only)* Cycle synthetic acoustic test scenes |
| `Q` | Quit immediately |

---

## Opt-In MCP Server (`--mcp`)

The built-in pure-Go stdio JSON-RPC 2.0 MCP server is **disabled by default** (`mcp_enabled: false`).

1. Open **Audio Studio → Settings → `MCP Server (--mcp)`** and toggle it to **`ENABLED`** (persisted at `$HOME/.config/audio-studio/config.json`).
2. Connect over SSH:

```bash
ssh zhenya@<cardputer-ip> /usr/share/APPLaunch/bin/audio-studio --mcp
```

### Exposed MCP Tools
- `audio_status` — Codec/PipeWire/SIM status, mixer PGA/ALC, loaded `.czml` SHA-256 & class tables, live dBFS.
- `audio_listen_classify` (`duration_ms`) — Live capture + `SoundNet-2D` top-3 classes, 32D embedding, pitch, and spectral diagnostics.
- `audio_spectrum_snapshot` (`sample_rate`, `scale`, `band: full|bass_500hz`) — 64-bar `{bar, freq_hz, db}` spectrum + `18–48 kHz` ultrasonic snapshot.
- `audio_belt_measure` (`target_hz`, `duration_ms`, `reset`) — High-resolution 3D-printer GT2 belt pluck frequency (`±0.2 Hz`), dB strength, 5-pluck median, and `TIGHTEN / OK / LOOSEN` advice.
- `audio_anomaly_check` (`learn_sec`) — Start baseline calibration or inspect fused `BandBaseline` + `AnomalyAE-2D` anomaly verdict & log.
- `audio_decode_signals` — Deterministic Goertzel DTMF, 50/60 Hz hum, T3 alarm, and ultrasonic beacon inspection.
- `audio_recordings_list` / `audio_recording_analyze` (`filename`) / `audio_recording_delete` (`filename`, `confirm: true`).
- `audio_profile_enroll` (`name`) / `audio_profile_match` — 32D Few-Shot custom acoustic profiles & bound trigger rules.
- `audio_profile_calibrate_background` (`duration_ms`) — Calibrate room noise prototypes for Background Contrast.
- `audio_profile_enroll_sequence` (`name`, `duration_ms`) — Record a `1.5–3.5 s` temporal DTW sound pattern.
- `audio_profile_enroll_keyword` (`name`, `builtin_word`, `duration_ms`) — Enroll a built-in or custom spoken offline `KWSNet-2D` wake-word.
- `audio_profile_auto_threshold` (`name`) — Compute optimal cosine threshold from positive exemplars & background.
- `audio_kws_listen` (`duration_ms`) — Run live offline `KWSNet-2D` voice command recognition.
- `audio_doppler_probe` (`carrier_hz`, `duration_ms`, `confirm_audio: true`) — Run bounded active ultrasonic Doppler motion probe.
- `audio_profile_set_trigger` (`name`, `script_path`, `enabled`, `min_similarity`, `cooldown_sec`) — Bind, update, or clear an executable script trigger on a custom profile.
- `audio_profile_test_trigger` (`name`, `confirm_exec: true`) — Manually test-run a profile's script and log the launch event.
- `audio_trigger_logs_list` (`limit`, `profile`) / `audio_trigger_logs_clear` (`confirm: true`) — Inspect or clear persistent script launch logs (`~/audio-studio/trigger_log.jsonl`).
- `audio_generate_tone` (`wave`, `freq_hz`, `duration_sec`, `level_pct`, `confirm_audio: true`) — Capped `<= 10s`, `<= 70%` volume.

---

## Build, Test & Package

```bash
go vet ./...
go test -race -cover ./...
go test -bench=. -benchmem ./internal/dsp ./internal/audioml
go run ./cmd/shots -out assets/screenshots -scale 1 -icon assets/images/audio-studio-icon.png
bash scripts/build_deb.sh
```
