package theme

import (
	"image/color"
	"sync"
)

type ThemeID string

const (
	ThemeDarkSlate  ThemeID = "dark_slate"
	ThemeLightClean ThemeID = "light_clean"
)

type Palette struct {
	ID            ThemeID
	NameKey       string
	Background    color.RGBA
	Surface       color.RGBA
	SurfaceAlt    color.RGBA
	Border        color.RGBA
	Primary       color.RGBA
	PrimaryFg     color.RGBA
	TextMain      color.RGBA
	TextMuted     color.RGBA
	SecondaryText color.RGBA
	Success       color.RGBA
	Warning       color.RGBA
	Danger        color.RGBA
	SuccessText   color.RGBA
	WarningText   color.RGBA
	DangerText    color.RGBA
	ActionFg      color.RGBA
	Focus         color.RGBA
	ControlBorder color.RGBA
}

var presets = map[ThemeID]Palette{
	ThemeDarkSlate: {
		ID: ThemeDarkSlate, NameKey: "theme.dark_slate",
		Background: color.RGBA{0x0F, 0x11, 0x17, 0xFF}, Surface: color.RGBA{0x18, 0x1B, 0x24, 0xFF},
		SurfaceAlt: color.RGBA{0x23, 0x27, 0x34, 0xFF}, Border: color.RGBA{0x2E, 0x34, 0x46, 0xFF},
		Primary: color.RGBA{0x3B, 0x82, 0xF6, 0xFF}, PrimaryFg: color.RGBA{0xFF, 0xFF, 0xFF, 0xFF},
		TextMain: color.RGBA{0xF3, 0xF4, 0xF6, 0xFF}, TextMuted: color.RGBA{0x9C, 0xA3, 0xAF, 0xFF},
		SecondaryText: color.RGBA{0xB5, 0xBE, 0xCD, 0xFF},
		Success:       color.RGBA{0x10, 0xB9, 0x81, 0xFF}, Warning: color.RGBA{0xF5, 0x9E, 0x0B, 0xFF}, Danger: color.RGBA{0xF8, 0x71, 0x71, 0xFF},
		SuccessText: color.RGBA{0x34, 0xD3, 0x99, 0xFF}, WarningText: color.RGBA{0xFB, 0xBF, 0x24, 0xFF}, DangerText: color.RGBA{0xFC, 0xA5, 0xA5, 0xFF},
		ActionFg: color.RGBA{0x08, 0x0E, 0x19, 0xFF}, Focus: color.RGBA{0x93, 0xC5, 0xFD, 0xFF}, ControlBorder: color.RGBA{0x79, 0x83, 0x99, 0xFF},
	},
	ThemeLightClean: {
		ID: ThemeLightClean, NameKey: "theme.light_clean",
		Background: color.RGBA{0xF8, 0xFA, 0xFC, 0xFF}, Surface: color.RGBA{0xFF, 0xFF, 0xFF, 0xFF},
		SurfaceAlt: color.RGBA{0xF1, 0xF5, 0xF9, 0xFF}, Border: color.RGBA{0xE2, 0xE8, 0xF0, 0xFF},
		Primary: color.RGBA{0x00, 0x68, 0x4A, 0xFF}, PrimaryFg: color.RGBA{0xFF, 0xFF, 0xFF, 0xFF},
		TextMain: color.RGBA{0x0F, 0x17, 0x2A, 0xFF}, TextMuted: color.RGBA{0x64, 0x74, 0x8B, 0xFF},
		SecondaryText: color.RGBA{0x47, 0x55, 0x69, 0xFF},
		Success:       color.RGBA{0x05, 0x96, 0x69, 0xFF}, Warning: color.RGBA{0xD9, 0x77, 0x06, 0xFF}, Danger: color.RGBA{0xDC, 0x26, 0x26, 0xFF},
		SuccessText: color.RGBA{0x06, 0x73, 0x4E, 0xFF}, WarningText: color.RGBA{0x92, 0x40, 0x0E, 0xFF}, DangerText: color.RGBA{0xB9, 0x1C, 0x1C, 0xFF},
		ActionFg: color.RGBA{0xFF, 0xFF, 0xFF, 0xFF}, Focus: color.RGBA{0x00, 0x68, 0x4A, 0xFF}, ControlBorder: color.RGBA{0x64, 0x74, 0x8B, 0xFF},
	},
}

func Normalize(id ThemeID) ThemeID {
	if id == "forest_neon" {
		return ThemeDarkSlate
	}
	if _, ok := presets[id]; ok {
		return id
	}
	return ThemeDarkSlate
}

type Manager struct {
	mu      sync.RWMutex
	current ThemeID
}

func NewManager(initial ThemeID) *Manager {
	return &Manager{current: Normalize(initial)}
}

func (m *Manager) Current() Palette {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return presets[m.current]
}

func (m *Manager) SetTheme(id ThemeID) bool {
	id = Normalize(id)
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := presets[id]; !ok {
		return false
	}
	m.current = id
	return true
}

func (m *Manager) AllThemes() []Palette {
	return []Palette{presets[ThemeDarkSlate], presets[ThemeLightClean]}
}
