package audioml

import (
	"embed"
	"fmt"
	"path/filepath"
)

//go:embed models/*.czml
var embeddedModels embed.FS

// ModelBundle holds the validated SoundNet-2D, AnomalyAE-2D, and KWSNet-2D neural models.
type ModelBundle struct {
	SoundNet       *CZMLModel
	SoundNetSource string
	AnomalyAE      *CZMLModel
	AnomalySource  string
	KWSNet         *CZMLModel
	KWSSource      string
}

// LoadModels loads embedded .czml v1 models and checks overrideDir for optional hot-swap replacements.
func LoadModels(overrideDir string) (*ModelBundle, error) {
	sn, snSrc, err := loadWithOverride(overrideDir, "soundnet_v1.czml", DomainAudioSoundNet, ValidateSoundNet)
	if err != nil {
		return nil, fmt.Errorf("audioml: load soundnet: %w", err)
	}
	ae, aeSrc, err := loadWithOverride(overrideDir, "anomaly_ae_v1.czml", DomainAudioAnomalyAE, ValidateAnomalyAE)
	if err != nil {
		return nil, fmt.Errorf("audioml: load anomaly_ae: %w", err)
	}
	kws, kwsSrc, _ := loadWithOverride(overrideDir, "kws_v1.czml", DomainAudioKWS, ValidateKWSNet)
	return &ModelBundle{
		SoundNet:       sn,
		SoundNetSource: snSrc,
		AnomalyAE:      ae,
		AnomalySource:  aeSrc,
		KWSNet:         kws,
		KWSSource:      kwsSrc,
	}, nil
}

// Infos returns UI/MCP-ready metadata descriptors for all loaded models.
func (b *ModelBundle) Infos() []ModelInfo {
	if b == nil {
		return nil
	}
	out := []ModelInfo{
		b.SoundNet.Info("SoundNet-2D", b.SoundNetSource),
		b.AnomalyAE.Info("AnomalyAE-2D", b.AnomalySource),
	}
	if b.KWSNet != nil {
		out = append(out, b.KWSNet.Info("KWSNet-2D", b.KWSSource))
	}
	return out
}

func loadWithOverride(
	overrideDir, filename string,
	domain CZMLDomain,
	validate func(*CZMLModel) error,
) (*CZMLModel, string, error) {
	if overrideDir != "" {
		overridePath := filepath.Join(overrideDir, filename)
		if m, err := LoadCZMLFile(overridePath, domain); err == nil {
			if verr := validate(m); verr == nil {
				return m, "override", nil
			}
		}
	}
	raw, err := embeddedModels.ReadFile("models/" + filename)
	if err != nil {
		return nil, "", fmt.Errorf("read embedded %s: %w", filename, err)
	}
	m, err := LoadCZMLBytes(raw, domain)
	if err != nil {
		return nil, "", err
	}
	if err := validate(m); err != nil {
		return nil, "", err
	}
	return m, "embedded", nil
}
