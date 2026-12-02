package main

// --- Pinned races (Characters tab "Set Race") ---
//
// /who reports the race a character currently APPEARS as, not the one they
// rolled: an enchanter illusion (or a mask, skeleton or wolf form) makes /who
// print a disguised race. The server already refuses non-playable races, but an
// illusion into another PLAYABLE race (say, Dark Elf → Human) still slips
// through and overwrites the real one — and the Magelo view's base-stat math
// keys off race, so the toon's stats come out wrong until the next honest
// sighting.
//
// A user can therefore pin a character's race. The pin lives only on this
// client (race_overrides.json next to filtered.json) and wins over every
// /who-derived value: cachedCharInfos applies it on read, so every reader of
// the character cache (Characters tab, Magelo, popouts, search, quests) sees
// the pinned race. It is never written into the cache file or sent upstream.
//
// The race list is a whitelist of the thirteen playable races. It must stay in
// step with RACE_BASE in frontend/src/lib/eqstats.js (which turns a race into
// base stats) and playableRaces in the server's whoTracker.go (canonical
// spellings, including "Half Elf" for the wiki's "Half-Elf").

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// playableRaceNames is the canonical spelling of every playable race,
// alphabetical — the Set Race menu's choices.
var playableRaceNames = []string{
	"Barbarian",
	"Dark Elf",
	"Dwarf",
	"Erudite",
	"Gnome",
	"Half Elf",
	"Halfling",
	"High Elf",
	"Human",
	"Iksar",
	"Ogre",
	"Troll",
	"Wood Elf",
}

// canonicalRaceName returns the canonical spelling of a playable race, or ""
// when s is not one (an illusion form, a mob race, or anything unrecognised).
func canonicalRaceName(s string) string {
	l := strings.ToLower(strings.TrimSpace(s))
	if l == "half-elf" {
		l = "half elf"
	}
	for _, r := range playableRaceNames {
		if strings.ToLower(r) == l {
			return r
		}
	}
	return ""
}

var (
	raceOverridesMu sync.RWMutex
	raceOverrides   = map[string]string{} // lower-cased name → canonical race
)

func raceOverridesPath() string {
	dir, _ := os.UserCacheDir()
	return filepath.Join(dir, "FuseBridgekeeper", "race_overrides.json")
}

// loadRaceOverrides reads the pinned races once at startup. Values are
// canonicalised; empty or non-playable ones are dropped.
func loadRaceOverrides() {
	data, err := os.ReadFile(raceOverridesPath())
	if err != nil {
		return
	}
	var m map[string]string
	if json.Unmarshal(data, &m) != nil {
		return
	}
	raceOverridesMu.Lock()
	defer raceOverridesMu.Unlock()
	for name, race := range m {
		k := strings.ToLower(strings.TrimSpace(name))
		if k == "" {
			continue
		}
		if r := canonicalRaceName(race); r != "" {
			raceOverrides[k] = r
		}
	}
}

// saveRaceOverridesLocked persists the pinned races. Caller holds
// raceOverridesMu (read or write).
func saveRaceOverridesLocked() error {
	data, err := json.MarshalIndent(raceOverrides, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(raceOverridesPath(), data)
}

// raceOverrideFor returns the user-pinned race for a character, if any.
func raceOverrideFor(name string) (string, bool) {
	raceOverridesMu.RLock()
	defer raceOverridesMu.RUnlock()
	r, ok := raceOverrides[strings.ToLower(name)]
	return r, ok
}

// countRaceOverrides is how many characters have a pinned race on this
// install (settings snapshot: a count, never which ones).
func countRaceOverrides() int {
	raceOverridesMu.RLock()
	defer raceOverridesMu.RUnlock()
	return len(raceOverrides)
}

// GetPlayableRaces returns the thirteen playable races in canonical spelling,
// for the Characters tab's Set Race menu.
func (a *App) GetPlayableRaces() []string {
	return append([]string(nil), playableRaceNames...)
}

// SetRaceOverride pins a character's race ("" clears the pin). /who results
// are ignored for a pinned character.
func (a *App) SetRaceOverride(name, race string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("no character name")
	}
	key := strings.ToLower(name)

	if strings.TrimSpace(race) == "" {
		raceOverridesMu.Lock()
		if _, had := raceOverrides[key]; !had {
			raceOverridesMu.Unlock()
			return nil
		}
		delete(raceOverrides, key)
		err := saveRaceOverridesLocked()
		raceOverridesMu.Unlock()
		if err != nil {
			return err
		}
		auditEvent("app_updatedcharacter_racecleared", "")
		addStatus("Characters: %s's race is no longer pinned — /who sightings set it again.", name)
		return nil
	}

	canonical := canonicalRaceName(race)
	if canonical == "" {
		return fmt.Errorf("unknown race %q", race)
	}
	raceOverridesMu.Lock()
	raceOverrides[key] = canonical
	err := saveRaceOverridesLocked()
	raceOverridesMu.Unlock()
	if err != nil {
		return err
	}
	// opts carries the race only — never the character name.
	auditEvent("app_updatedcharacter_race", canonical)
	addStatus("Characters: %s's race is set to %s — /who sightings no longer change it.", name, canonical)
	return nil
}
