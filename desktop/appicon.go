package main

import (
	"embed"
	"slices"
)

//go:embed build/appicon.svg build/icons/*.svg
var iconFiles embed.FS

// AppIcon is a Dock icon choice; ID "" is the bundle's own icon.
type AppIcon struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	SVG  string `json:"svg"`
}

var appIcons = []AppIcon{
	{ID: "", Name: "Tandem"},
	{ID: "paper", Name: "Paper"},
	{ID: "ink", Name: "Ink"},
	{ID: "sunset", Name: "Sunset"},
	{ID: "brutal", Name: "Neo-brutal"},
}

func iconSVG(id string) []byte {
	path := "build/appicon.svg"
	if id != "" {
		path = "build/icons/" + id + ".svg"
	}
	data, _ := iconFiles.ReadFile(path)
	return data
}

func knownIcon(id string) bool {
	return slices.ContainsFunc(appIcons, func(i AppIcon) bool { return i.ID == id })
}

// AppIcons lists the Dock icons with their artwork for previews.
func (a *App) AppIcons() []AppIcon {
	out := slices.Clone(appIcons)
	for i := range out {
		out[i].SVG = string(iconSVG(out[i].ID))
	}
	return out
}

// applyAppIcon only lasts while the app runs; Finder and a quit app's Dock
// tile keep the bundle icon.
func applyAppIcon(id string) {
	if id == "" {
		setDockIcon(nil)
		return
	}
	setDockIcon(iconSVG(id))
}
