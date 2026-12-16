package gfx

// scale.go - how big the console's font is drawn on a screen of a given
// width (W51-S02, E32.F03): scale 2 (12x20-pixel cells) up to 2,559 pixels
// wide, as on 1024x768 and a 1920x1080 monitor's native mode, then one
// more for each 1,280 pixels, so a 4K screen keeps readable text. Pure.
// Docs: docs/04-plan/waves/WAVE-51-quality-of-life.md (S02).

// ConsoleScale is the console's font scale on a screen widthPx wide.
func ConsoleScale(widthPx int) int { return max(2, widthPx/1280) }
