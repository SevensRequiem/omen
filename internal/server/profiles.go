package server

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/SevensRequiem/omen/internal/history"
)

// storeErr answers for a failed store call. The store's own refusals are
// written for whoever typed the input; anything else is the database's and
// goes to the log only.
func (a *api) storeErr(w http.ResponseWriter, r *http.Request, op string, err error) {
	switch {
	case errors.Is(err, history.ErrInvalid), errors.Is(err, history.ErrTooManyProfiles):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, history.ErrProfileExists), errors.Is(err, history.ErrProfileChanged):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, history.ErrNoProfile):
		writeErr(w, http.StatusNotFound, "no such profile")
	default:
		a.log.LogAttrs(r.Context(), slog.LevelError, op+" failed", slog.Any("err", err))
		writeErr(w, http.StatusInternalServerError, "internal error")
	}
}

// profileNames leaves out the birth data, which most callers don't need.
func (a *api) profileNames(w http.ResponseWriter, r *http.Request) {
	saved, err := a.store.Profiles(r.Context())
	if err != nil {
		a.storeErr(w, r, "profile list", err)
		return
	}
	names := []string{}
	for _, p := range saved {
		names = append(names, p.Name)
	}
	writeJSON(w, http.StatusOK, names)
}

func (a *api) sendProfile(w http.ResponseWriter, r *http.Request, status int, name string) {
	p, err := a.store.Profile(r.Context(), name)
	if err != nil {
		a.storeErr(w, r, "profile read", err)
		return
	}
	writeJSON(w, status, p)
}

func (a *api) getProfile(w http.ResponseWriter, r *http.Request) {
	a.sendProfile(w, r, http.StatusOK, r.PathValue("name"))
}

func (a *api) createProfile(w http.ResponseWriter, r *http.Request) {
	var p history.Profile
	if !decode(w, r, maxBody, &p) {
		return
	}
	if err := a.store.CreateProfile(r.Context(), p); err != nil {
		a.storeErr(w, r, "profile create", err)
		return
	}
	a.sendProfile(w, r, http.StatusCreated, p.Name)
}

func (a *api) updateProfile(w http.ResponseWriter, r *http.Request) {
	var p history.Profile
	if !decode(w, r, maxBody, &p) {
		return
	}
	// Without one a stale copy would quietly undo whatever was saved meanwhile.
	if p.Rev == "" {
		writeErr(w, http.StatusBadRequest, "rev is missing: read the profile and send its rev back")
		return
	}
	if err := a.store.UpdateProfile(r.Context(), r.PathValue("name"), p); err != nil {
		a.storeErr(w, r, "profile update", err)
		return
	}
	a.sendProfile(w, r, http.StatusOK, p.Name)
}

func (a *api) deleteProfile(w http.ResponseWriter, r *http.Request) {
	found, err := a.store.DeleteProfile(r.Context(), r.PathValue("name"))
	if err == nil && !found {
		err = history.ErrNoProfile
	}
	if err != nil {
		a.storeErr(w, r, "profile delete", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) setDefaultProfile(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, maxBody, &in) {
		return
	}
	if err := a.store.SetDefaultProfile(r.Context(), in.Name); err != nil {
		a.storeErr(w, r, "profile default", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) exportProfiles(w http.ResponseWriter, r *http.Request) {
	saved, err := a.store.Profiles(r.Context())
	if err != nil {
		a.storeErr(w, r, "profile export", err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (a *api) importProfiles(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Profiles []history.Profile `json:"profiles"`
		Replace  bool              `json:"replace"`
	}
	if !decode(w, r, maxImportBody, &in) {
		return
	}
	if in.Profiles == nil {
		writeErr(w, http.StatusBadRequest, "profiles is missing")
		return
	}
	if err := a.store.ImportProfiles(r.Context(), in.Profiles, in.Replace); err != nil {
		a.storeErr(w, r, "profile import", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
