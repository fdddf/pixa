package tui

import "github.com/charmbracelet/lipgloss"

// Colours are adaptive so the TUI stays readable on light terminals.
var (
	colAccent = lipgloss.AdaptiveColor{Light: "#0b7285", Dark: "#4dd0e1"}
	colDim    = lipgloss.AdaptiveColor{Light: "#868e96", Dark: "#7a8288"}
	colWarn   = lipgloss.AdaptiveColor{Light: "#c92a2a", Dark: "#ff6b6b"}
	colOK     = lipgloss.AdaptiveColor{Light: "#2b8a3e", Dark: "#69db7c"}
	colMark   = lipgloss.AdaptiveColor{Light: "#5f3dc4", Dark: "#b197fc"}

	styTitle    = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	styDim      = lipgloss.NewStyle().Foreground(colDim)
	styWarn     = lipgloss.NewStyle().Foreground(colWarn)
	styOK       = lipgloss.NewStyle().Foreground(colOK)
	styMark     = lipgloss.NewStyle().Foreground(colMark)
	styKey      = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	styCursor   = lipgloss.NewStyle().Bold(true).Foreground(colAccent)
	styRule     = lipgloss.NewStyle().Foreground(colDim)
	styBadge    = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	styLabel    = lipgloss.NewStyle().Foreground(colDim)
	stySelected = lipgloss.NewStyle().Bold(true)
)
