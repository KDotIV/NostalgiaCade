// Package gamemetadata defines the presentation data carried from a catalog
// edition into an installed game. It has no database or desktop dependencies.
package gamemetadata

import (
	"fmt"
	"net/url"
	"time"
)

type Details struct {
	EditionID       string   `json:"editionId,omitempty"`
	Platform        string   `json:"platform,omitempty"`
	Region          string   `json:"region,omitempty"`
	ReleaseYear     int      `json:"releaseYear,omitempty"`
	ReleaseDate     string   `json:"releaseDate,omitempty"`
	PlayersMin      int      `json:"playersMin,omitempty"`
	PlayersMax      int      `json:"playersMax,omitempty"`
	OnlineSupported *bool    `json:"onlineSupported,omitempty"`
	ArtworkURL      string   `json:"artworkUrl,omitempty"`
	Sources         []string `json:"sources,omitempty"`
}

func (d Details) Validate() error {
	if len(d.EditionID) > 64 || len(d.Platform) > 80 || len(d.Region) > 80 || d.ReleaseYear != 0 && (d.ReleaseYear < 1950 || d.ReleaseYear > 2200) || d.PlayersMin < 0 || d.PlayersMax < d.PlayersMin || d.PlayersMax > 256 || len(d.Sources) > 16 {
		return fmt.Errorf("invalid game display metadata")
	}
	if d.ReleaseDate != "" {
		date, err := time.Parse("2006-01-02", d.ReleaseDate)
		if err != nil || date.Year() < 1950 || date.Year() > 2200 {
			return fmt.Errorf("releaseDate must be an ISO calendar date")
		}
	}
	for _, raw := range append(append([]string{}, d.Sources...), d.ArtworkURL) {
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || len(raw) > 2048 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return fmt.Errorf("metadata links must be HTTPS URLs")
		}
	}
	return nil
}
