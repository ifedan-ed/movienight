package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"movienight/server/internal/clients"
)

// arrService is what `admin arr check` reads of Radarr or Sonarr.
type arrService interface {
	Enabled() bool
	RootFolders(ctx context.Context) ([]clients.RootFolder, error)
	QualityProfiles(ctx context.Context) ([]clients.QualityProfile, error)
	Settings() (rootFolder string, qualityProfile int)
}

// arrCheck lists Radarr's and Sonarr's root folders and quality profiles,
// marking the ones the settings name, and fails when a setting names one
// they don't have (a request would be refused). It only reads.
func arrCheck(ctx context.Context, w io.Writer, radarr *clients.Radarr, sonarr *clients.Sonarr) error {
	var problems []error
	for _, s := range []struct {
		name, prefix string
		svc          arrService
	}{{"Radarr", "RADARR", radarr}, {"Sonarr", "SONARR", sonarr}} {
		if !s.svc.Enabled() {
			fmt.Fprintf(w, "%s: not set up (%s_URL is empty), so %s can't be requested.\n\n", s.name, s.prefix,
				map[string]string{"Radarr": "films", "Sonarr": "shows"}[s.name])
			continue
		}
		folder, profile := s.svc.Settings()
		folders, err := s.svc.RootFolders(ctx)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		profiles, err := s.svc.QualityProfiles(ctx)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		fmt.Fprintf(w, "%s root folders (%s_ROOT_FOLDER):\n", s.name, s.prefix)
		found := false
		for _, f := range folders {
			mark := "  "
			if f.Path == folder {
				mark, found = "* ", true
			}
			fmt.Fprintf(w, "  %s%s  (%.0f GB free)\n", mark, f.Path, f.FreeSpace/1e9)
		}
		if !found {
			problems = append(problems, fmt.Errorf("%s_ROOT_FOLDER %q is not one of %s's root folders", s.prefix, folder, s.name))
		}
		fmt.Fprintf(w, "%s quality profiles (%s_QUALITY_PROFILE is the id):\n", s.name, s.prefix)
		found = false
		for _, p := range profiles {
			mark := "  "
			if p.ID == profile {
				mark, found = "* ", true
			}
			fmt.Fprintf(w, "  %s%d  %s\n", mark, p.ID, p.Name)
		}
		if !found {
			problems = append(problems, fmt.Errorf("%s_QUALITY_PROFILE %d is not one of %s's quality profiles", s.prefix, profile, s.name))
		}
		fmt.Fprintln(w)
	}
	if len(problems) > 0 {
		return errors.Join(problems...)
	}
	fmt.Fprintln(w, "The settings name real folders and profiles (marked *).")
	return nil
}
