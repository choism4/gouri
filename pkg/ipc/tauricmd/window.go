package tauricmd

// ProgressBarState is tauri::window::ProgressBarState. The command
// visitor accepts any u64. A platform may clamp it later for display.
type ProgressBarState struct {
	Status   *string `json:"status"`
	Progress *uint64 `json:"progress"`
}

func (p *ProgressBarState) UnmarshalJSON(data []byte) error { return Unmarshal(data, p) }
func (p *ProgressBarState) UnmarshalTauriValue(input Value) error {
	var out ProgressBarState
	if err := DecodeStructValue(input, "ProgressBarState", false,
		Field{Name: "status", Dest: &out.Status, Integer: "ProgressBarStatus"},
		Field{Name: "progress", Dest: &out.Progress}); err != nil {
		return err
	}
	*p = out
	return nil
}

// WindowEffectsConfig is the Tauri window effects record. Effects are
// tried in declaration order. Optional properties are omitted on output.
type WindowEffectsConfig struct {
	Effects     []string `json:"effects"`
	State       *string  `json:"state,omitempty"`
	Radius      *float64 `json:"radius,omitempty"`
	Color       *Color   `json:"color,omitempty"`
	Interactive bool     `json:"interactive"`
}

// ClassicWindowEffectsConfig predates the Liquid Glass variants and the
// interactive field in tauri-utils 2.10.
type ClassicWindowEffectsConfig struct {
	Effects []string `json:"effects"`
	State   *string  `json:"state,omitempty"`
	Radius  *float64 `json:"radius,omitempty"`
	Color   *Color   `json:"color,omitempty"`
}

func (c *WindowEffectsConfig) UnmarshalJSON(data []byte) error {
	return DecodeNewtype(data, Field{Dest: c})
}
func (c *ClassicWindowEffectsConfig) UnmarshalJSON(data []byte) error {
	return DecodeNewtype(data, Field{Dest: c})
}

func decodeEffects(input Value, colorHint string, interactive *bool) (ClassicWindowEffectsConfig, error) {
	var out ClassicWindowEffectsConfig
	effect := "ClassicWindowEffect"
	if interactive != nil {
		effect = "WindowEffect"
	}
	fields := []Field{
		{Name: "effects", Dest: &out.Effects, Integer: effect},
		{Name: "state", Dest: &out.State, Integer: "WindowEffectState"},
		{Name: "radius", Dest: &out.Radius},
		{Name: "color", Dest: &out.Color, Integer: colorHint},
	}
	if interactive != nil {
		fields = append(fields, Field{Name: "interactive", Dest: interactive, Default: true})
	}
	err := DecodeStructValue(input, "WindowEffectsConfig", true, fields...)
	return out, err
}
func (c *WindowEffectsConfig) UnmarshalTauriValueWithHint(input Value, colorHint string) error {
	var interactive bool
	out, err := decodeEffects(input, colorHint, &interactive)
	if err != nil {
		return err
	}
	*c = WindowEffectsConfig{Effects: out.Effects, State: out.State, Radius: out.Radius, Color: out.Color, Interactive: interactive}
	return nil
}
func (c *ClassicWindowEffectsConfig) UnmarshalTauriValueWithHint(input Value, colorHint string) error {
	if colorHint == "" {
		colorHint = "ColorRadix"
	}
	out, err := decodeEffects(input, colorHint, nil)
	if err == nil {
		*c = out
	}
	return err
}
