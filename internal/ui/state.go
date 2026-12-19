package ui

import (
	"time"

	"audio-studio/internal/audio"
	"audio-studio/internal/audioml"
	"audio-studio/internal/config"
	"audio-studio/internal/dsp"
	"audio-studio/internal/trigger"
	"audio-studio/internal/wavfile"
)

const (
	// WaterfallRows is the vertical history depth of the 320x170 spectrogram waterfall.
	WaterfallRows = 44
)

// Tab identifies the active screen in Audio Studio.
type Tab int

const (
	TabHome Tab = iota
	TabListen
	TabSpectrum
	TabAnomaly
	TabSaved
	TabSettings
	TabBelt
	TabScope
	TabUltra
	TabMatch
	TabGen
)

// Title returns the header breadcrumb title for each screen.
func (t Tab) Title() string {
	switch t {
	case TabListen:
		return "< LISTEN & CLASSIFY"
	case TabSpectrum:
		return "< SPECTRUM WATERFALL"
	case TabAnomaly:
		return "< ANOMALY WATCH"
	case TabSaved:
		return "< MY RECORDINGS"
	case TabSettings:
		return "< SETTINGS"
	case TabBelt:
		return "< BELT TUNER (3D)"
	case TabScope:
		return "< SCOPE & TUNER"
	case TabUltra:
		return "< ULTRASONIC & SIGS"
	case TabMatch:
		return "< SOUND MATCH (32D)"
	case TabGen:
		return "< TONE & SWEEP GEN"
	default:
		return "AUDIO STUDIO"
	}
}

// ChromeState holds header, toast, help modal, and exit confirmation state.
type ChromeState struct {
	Tab         Tab
	SimMode     bool
	DeviceLabel string
	ToastText   string
	ToastCol    uint16
	ToastTicks  int
	HelpOpen    bool
	HelpPage    int
	ExitConfirm bool
}

// HomeState tracks the Home Menu cursor and scroll offset.
type HomeState struct {
	Cursor int
	Scroll int
}

// ListenState tracks Listen & Classify capture/freeze/last-clip status.
type ListenState struct {
	Frozen       bool
	FrozenFrame  audio.AcousticFrame
	LastSaved    string
	LastClipPath string
	Playing      bool
}

// PeakMode selects how Spectrum Waterfall amber peak caps behave.
type PeakMode int

const (
	PeakDecay PeakMode = iota // Falling peak caps (~0.55s hold, then smooth dB decay)
	PeakHold                  // Sticky max-hold until reset or mode change
	PeakOff                   // No peak cap overlay
)

// ButtonLabel returns the compact softkey label for PeakMode.
func (m PeakMode) ButtonLabel() string {
	switch m {
	case PeakHold:
		return "HOLD"
	case PeakOff:
		return "OFF"
	default:
		return "PEAK"
	}
}

// SpecState tracks Spectrum Waterfall display scale, band zoom, cursor, peak caps, and history ring.
type SpecState struct {
	Scale       dsp.ScaleMode
	LowBandZoom bool
	PeakMode    PeakMode
	Frozen      bool
	CursorCol   int
	Peaks       [dsp.DisplayBins]float32
	PeakAge     [dsp.DisplayBins]uint8
	Waterfall   [WaterfallRows][dsp.DisplayBins]float32
	WFHead      int
	WFFilled    int
}

// BeltState tracks 3D-printer GT2 belt tuning target, preset, and CoreXY Belt A vs Belt B comparison.
type BeltState struct {
	PresetIdx int
	TargetHz  float32
	LiveOnly  bool
	SlotB     bool
	BeltAHz   float32
	BeltBHz   float32
}

// AnomalyState tracks Anomaly Watch scrolling & armed auto-record state.
type AnomalyState struct {
	ShowLog bool
}

// ScopeState tracks Oscilloscope vertical gain & trigger hold.
type ScopeState struct {
	GainX  int // 1, 2, or 4
	Frozen bool
}

// UltraState tracks Ultrasonic & Signals sub-tab (SCAN | DOPPLER | HEAR), DTMF history, and peaks.
type UltraState struct {
	Mode        audio.UltraLabMode
	CarrierIdx  int
	HeteroLOHz  float64
	HeteroGain  float32
	TXActive    bool
	DTMFHistory string
	LastDTMF    string
	DTMFHold    int
	UltraPeaks  [dsp.DisplayBins]float32
}

// MatchSubView selects the active panel inside Sound Match (32D).
type MatchSubView int

const (
	MatchList MatchSubView = iota
	MatchAddMenu
	MatchPickWav
	MatchAddKWS
	MatchConfig
	MatchBrowse
	MatchEditPath
	MatchLogs
)

// DirEntry represents one filesystem entry inside the script directory browser.
type DirEntry struct {
	Name  string
	Path  string
	IsDir bool
	Exec  bool
}

// MatchState tracks 32D Few-Shot custom acoustic profiles, sequences, KWS words, triggers, and logs.
type MatchState struct {
	Cursor           int
	Profiles         []audioml.SoundProfile
	ConfirmDelete    bool
	NextSeq          int
	SubView          MatchSubView
	AddCursor        int
	WavCursor        int
	KWSCursor        int
	CfgCursor        int
	BrowseDir        string
	BrowseEntries    []DirEntry
	BrowseCursor     int
	EditBuf          string
	EditCursor       int
	Logs             []trigger.Event
	LogCursor        int
	LogDetail        bool
	ConfirmClearLogs bool
	LastTriggerSeq   uint64
}

// GenState tracks Tone & Sweep Generator parameters.
type GenState struct {
	Wave     dsp.WaveformKind
	FreqHz   float64
	LevelPct int // 10..70%
	Playing  bool
}

// SavedWaveCols is the horizontal resolution of the clip waveform player envelope.
const SavedWaveCols = 296

// SavedSortMode selects the sort order in My Recordings.
type SavedSortMode int

const (
	SortNewest SavedSortMode = iota
	SortOldest
	SortName
)

// SavedState tracks My Recordings folder tab (Manual vs Anomalies), sort order, multi-select, waveform player, and analysis preview.
type SavedState struct {
	Items         []wavfile.ClipMeta
	ShowAnomalies bool
	SortMode      SavedSortMode
	Cursor        int
	Selected      map[string]bool
	ConfirmDelete bool
	PlayerOpen    bool
	PlayerMeta    wavfile.ClipMeta
	WaveMin       [SavedWaveCols]float32
	WaveMax       [SavedWaveCols]float32
	Playing       bool
	PlayStartedAt time.Time
	Analyzed      *audio.AcousticFrame
	AnalyzedName  string
}

// SettingsState tracks Settings cursor and persisted config path.
type SettingsState struct {
	Settings   config.Settings
	ConfigPath string
	Cursor     int
}
