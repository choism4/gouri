package main

import (
	"fmt"
	"strings"

	"github.com/choism4/gouri/pkg/core"
)

// The application menu categories and LSApplicationCategoryType identifiers
// accepted by tauri-bundler 2.8.1 (bundle/category.rs). Only values from this
// table enter the desktop file or Info.plist.
type appCategory struct {
	desktop string
	mac     string
}

var categories = map[string]appCategory{
	"business":             {"Office;", "business"},
	"developertool":        {"Development;", "developer-tools"},
	"education":            {"Education;", "education"},
	"entertainment":        {"Network;", "entertainment"},
	"finance":              {"Office;Finance;", "finance"},
	"game":                 {"Game;", "games"},
	"actiongame":           {"Game;ActionGame;", "action-games"},
	"adventuregame":        {"Game;AdventureGame;", "adventure-games"},
	"arcadegame":           {"Game;ArcadeGame;", "arcade-games"},
	"boardgame":            {"Game;BoardGame;", "board-games"},
	"cardgame":             {"Game;CardGame;", "card-games"},
	"casinogame":           {"Game;", "casino-games"},
	"dicegame":             {"Game;", "dice-games"},
	"educationalgame":      {"Game;Education;", "educational-games"},
	"familygame":           {"Game;", "family-games"},
	"kidsgame":             {"Game;KidsGame;", "kids-games"},
	"musicgame":            {"Game;", "music-games"},
	"puzzlegame":           {"Game;LogicGame;", "puzzle-games"},
	"racinggame":           {"Game;", "racing-games"},
	"roleplayinggame":      {"Game;RolePlaying;", "role-playing-games"},
	"simulationgame":       {"Game;Simulation;", "simulation-games"},
	"sportsgame":           {"Game;SportsGame;", "sports-games"},
	"strategygame":         {"Game;StrategyGame;", "strategy-games"},
	"triviagame":           {"Game;", "trivia-games"},
	"wordgame":             {"Game;", "word-games"},
	"graphicsanddesign":    {"Graphics;", "graphics-design"},
	"healthcareandfitness": {"Science;", "healthcare-fitness"},
	"lifestyle":            {"Education;", "lifestyle"},
	"medical":              {"Science;MedicalSoftware;", "medical"},
	"music":                {"AudioVideo;Audio;Music;", "music"},
	"news":                 {"Network;News;", "news"},
	"photography":          {"Graphics;Photography;", "photography"},
	"productivity":         {"Office;", "productivity"},
	"reference":            {"Education;", "reference"},
	"socialnetworking":     {"Network;", "social-networking"},
	"sports":               {"Education;Sports;", "sports"},
	"travel":               {"Education;", "travel"},
	"utility":              {"Utility;", "utilities"},
	"video":                {"AudioVideo;Video;", "video"},
	"weather":              {"Science;", "weather"},
}

func categoryFor(cfg core.Config) (appCategory, error) {
	if cfg.Bundle.Category == "" {
		// Native projects have traditionally appeared under Utilities.
		if cfg.Build.CargoPackageName == "" {
			return appCategory{desktop: "Utility;"}, nil
		}
		return appCategory{}, nil
	}
	key := strings.TrimPrefix(strings.ToLower(cfg.Bundle.Category), "public.app-category.")
	key = strings.ReplaceAll(strings.ReplaceAll(key, " ", ""), "-", "")
	switch key {
	case "developer", "development", "developertools":
		key = "developertool"
	case "logicgame":
		key = "puzzlegame"
	case "rpg", "roleplaying":
		key = "roleplayinggame"
	case "graphicdesign", "graphicsdesign":
		key = "graphicsanddesign"
	case "healthcarefitness", "fitness":
		key = "healthcareandfitness"
	case "medicalsoftware":
		key = "medical"
	case "socialnetwork":
		key = "socialnetworking"
	case "utilities":
		key = "utility"
	default:
		if strings.HasSuffix(key, "games") {
			key = strings.TrimSuffix(key, "s")
		}
	}
	cat, ok := categories[key]
	if !ok {
		return appCategory{}, fmt.Errorf("invalid bundle.category %q", cfg.Bundle.Category)
	}
	return cat, nil
}
