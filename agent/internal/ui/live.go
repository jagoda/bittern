package ui

import (
	"net/http"
	"net/url"
	"strings"

	"bittern.invalid/agent/internal/auth"
	"bittern.invalid/agent/internal/config"
	"bittern.invalid/agent/internal/livestream"
	"bittern.invalid/agent/internal/render"
	"bittern.invalid/agent/internal/status"
)

// liveCameraLink is one entry in the single-camera picker.
type liveCameraLink struct {
	ID       string
	Name     string
	Profile  string
	Selected bool
	URL      string
}

// liveSelection is the camera shown in the player. It carries no stream name,
// camera address, credential or media URL beyond Bittern's own routes.
type liveSelection struct {
	ID          string
	Name        string
	Profile     string
	ProfileName string
	Quality     string
	Manual      string
	Automatic   bool
	OneStream   bool
	Profiles    []liveProfileChoice
	StatusURL   string
	SnapshotURL string
	MediaBase   string
	LoginURL    string
	ProfileHint string
	Disabled    bool
	KioskViewer bool
	ElementID   string
	TileIndex   int
	PaneNumber  int
	InGrid      bool
}

type liveProfileChoice struct {
	Name     string
	Label    string
	URL      string
	Selected bool
}

// liveView is the whole live page data.
type liveView struct {
	Cameras     []liveCameraLink
	Selected    *liveSelection
	Grid        *liveGrid
	Profile     string
	ProfileName string
	StatusURL   string
	NoCameras   bool
}

// kioskViewer reports whether the current kiosk request is the unauthenticated
// live-only viewer.
func (h *handler) kioskViewer(r *http.Request) bool {
	if !isKioskRequest(r) {
		return false
	}
	session := auth.SessionFromContext(r.Context())
	return session == nil || !session.Authenticated
}

func applyKioskViewer(grid *liveGrid, viewer bool) {
	if grid == nil {
		return
	}
	grid.KioskViewer = viewer
	for index := range grid.Panes {
		grid.Panes[index].KioskViewer = viewer
		if grid.Panes[index].Player != nil {
			grid.Panes[index].Player.KioskViewer = viewer
		}
	}
	for index := range grid.CameraTemplates {
		grid.CameraTemplates[index].KioskViewer = viewer
	}
}

// showLive renders the wall from the per-device layout cookie. The server
// resolves the panes; the browser measures the viewport and owns the capacity
// (ADR 0037 sections 1, 3 and 4).
func (h *handler) showLive(w http.ResponseWriter, r *http.Request) {
	cameras, ok := h.liveCameras(w, r)
	if !ok {
		return
	}
	viewer := h.kioskViewer(r)
	if len(cameras) == 0 {
		h.render(w, r, http.StatusOK, "live", pageData{
			Title:       "Live",
			Preview:     h.preview,
			KioskViewer: viewer,
			Live:        liveView{NoCameras: true},
		})
		return
	}
	grid := resolveLiveGridWithPreference(liveLayoutFromRequest(r), cameras, liveCSRF(r), isKioskRequest(r))
	h.annotateOneStreamReasons(&grid)
	grid.Preview = h.preview
	applyKioskViewer(&grid, viewer)
	h.render(w, r, http.StatusOK, "live", pageData{
		Title:       "Live",
		Preview:     h.preview,
		KioskViewer: viewer,
		BodyClass:   "live-wall-page",
		Live:        liveView{Grid: &grid},
	})
}

// showLiveCamera opens the camera named in the route. A camera removed from
// the configuration is a 404 page, not a player pointed at an old address.
func (h *handler) showLiveCamera(w http.ResponseWriter, r *http.Request) {
	cameras, ok := h.liveCameras(w, r)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("camera"))
	for _, camera := range cameras {
		if camera.ID == id {
			h.renderLive(w, r, cameras, id)
			return
		}
	}
	h.render(w, r, http.StatusNotFound, "error", pageData{
		Title:     "That camera is no longer in the configuration",
		Message:   "The camera may have been removed, or it belongs to another setup. Nothing was changed.",
		NextStep:  "Open the live page and choose another camera.",
		BackURL:   BasePath + "/live",
		BackLabel: "Open live",
	})
}

// showLiveStatus is the sibling poll. It carries server-owned camera state
// only; the player is a separate, stable node outside this swap.
func (h *handler) showLiveStatus(w http.ResponseWriter, r *http.Request) {
	cameras, ok := h.liveCameras(w, r)
	if !ok {
		return
	}
	id := strings.TrimSpace(r.PathValue("camera"))
	for _, camera := range cameras {
		if camera.ID == id {
			h.render(w, r, http.StatusOK, "live-status", pageData{
				Live: liveView{Selected: &liveSelection{
					ID:       camera.ID,
					Name:     camera.Name,
					Disabled: !camera.IsEnabled(),
				}},
			})
			return
		}
	}
	http.Error(w, "Camera no longer in the configuration.", http.StatusNotFound)
}

func (h *handler) liveCameras(w http.ResponseWriter, r *http.Request) ([]config.Camera, bool) {
	cfg, validationErrors := config.Load(h.configPath())
	if len(validationErrors) != 0 || cfg == nil {
		h.renderError(w, r, "Bittern could not read the saved configuration, so it cannot show the live view. Nothing was changed.", false)
		return nil, false
	}
	cameras := make([]config.Camera, 0, len(cfg.Cameras))
	for _, camera := range cfg.Cameras {
		if camera.IsEnabled() {
			cameras = append(cameras, camera)
		}
	}
	return cameras, true
}

// annotateOneStreamReasons replaces the generic one-stream note with the
// stored reason for that camera. A camera whose health has not been read keeps
// the generic note.
func (h *handler) annotateOneStreamReasons(grid *liveGrid) {
	if grid == nil {
		return
	}
	for index := range grid.Panes {
		if grid.Panes[index].OneStream && grid.Panes[index].Occupied {
			grid.Panes[index].OneStreamReason = h.oneStreamReason(grid.Panes[index].CameraID)
		}
	}
	for index := range grid.CameraTemplates {
		if grid.CameraTemplates[index].OneStream {
			grid.CameraTemplates[index].ProfileHint = h.oneStreamReason(grid.CameraTemplates[index].ID)
		}
	}
	for index := range grid.Panes {
		if grid.Panes[index].Number == grid.Selected.Number {
			grid.Panes[index].OneStreamReason = h.oneStreamReason(grid.Panes[index].CameraID)
			grid.Selected = grid.Panes[index]
			break
		}
	}
}

func (h *handler) oneStreamReason(cameraID string) string {
	const fallback = "One stream. This camera does not report a second stream, so main and sub use the same picture."
	health := status.LoadCameraHealth(h.stateRootPath())[cameraID]
	if health.Profiles != nil {
		if detail := strings.TrimSpace(health.Profiles.Detail); detail != "" {
			return detail
		}
	}
	return fallback
}

// renderLive is the single-camera view: one pane of the wall, with the camera
// fixed by the route and the profile chosen by the page's own link control.
// ADR 0034 section 5 keeps this route; ADR 0037 gives it the wall's pane and
// overlay.
func (h *handler) renderLive(w http.ResponseWriter, r *http.Request, cameras []config.Camera, id string) {
	var selected config.Camera
	found := false
	for _, camera := range cameras {
		if camera.ID == id {
			selected = camera
			found = true
			break
		}
	}
	if !found {
		h.render(w, r, http.StatusNotFound, "error", pageData{
			Title:     "That camera is not available",
			Message:   "The camera is disabled or no longer in the configuration.",
			NextStep:  "Open the live page and choose another camera.",
			BackURL:   BasePath + "/live",
			BackLabel: "Open live",
		})
		return
	}
	requestedProfile := strings.TrimSpace(r.URL.Query().Get("profile"))
	profile := requestedProfile
	if !livestream.ValidProfile(profile) {
		profile = livestream.ProfileMain
		// The kiosk single-camera route keeps the explicit profile link's
		// choice, but an unqualified kiosk view prefers the distinct sub
		// stream just like the wall's automatic pane.
		if requestedProfile == "" && isKioskRequest(r) && liveHasDistinctSubProfile(selected) {
			profile = livestream.ProfileSub
		}
	}
	links := make([]liveCameraLink, 0, len(cameras))
	for _, camera := range cameras {
		links = append(links, liveCameraLink{
			ID:       camera.ID,
			Name:     camera.Name,
			Profile:  profile,
			Selected: camera.ID == id,
			URL:      BasePath + "/live/" + url.PathEscape(camera.ID) + "?profile=" + url.QueryEscape(profile),
		})
	}
	profiles := make([]liveProfileChoice, 0, len(livestream.Profiles()))
	for _, choice := range livestream.Profiles() {
		profiles = append(profiles, liveProfileChoice{
			Name:     choice,
			Label:    livestream.ProfileLabel(choice),
			URL:      BasePath + "/live/" + url.PathEscape(id) + "?profile=" + url.QueryEscape(choice),
			Selected: choice == profile,
		})
	}
	oneStream := len(render.DistinctLiveQualities(selected)) < 2
	oneStreamReason := h.oneStreamReason(selected.ID)
	selection := &liveSelection{
		ID:          selected.ID,
		Name:        selected.Name,
		Profile:     profile,
		ProfileName: livestream.ProfileLabel(profile),
		Quality:     profile,
		Automatic:   false,
		OneStream:   oneStream,
		Profiles:    profiles,
		StatusURL:   BasePath + "/live/" + url.PathEscape(selected.ID) + "/status",
		SnapshotURL: BasePath + "/live/media/" + url.PathEscape(selected.ID) + "/" + url.PathEscape(profile) + "/snapshot.jpg",
		MediaBase:   BasePath + "/live/media/" + url.PathEscape(selected.ID) + "/" + url.PathEscape(profile),
		LoginURL:    BasePath + "/login?next=" + url.QueryEscape(BasePath+"/live/"+selected.ID),
		ProfileHint: oneStreamReason,
		ElementID:   "live-player",
		TileIndex:   -1,
	}
	pane := livePane{
		Number:          1,
		Area:            "p1",
		TitleID:         "live-camera-title",
		PaneID:          "live-pane-1",
		Visible:         true,
		Occupied:        true,
		Label:           selected.Name,
		CameraID:        selected.ID,
		CameraName:      selected.Name,
		Quality:         profile,
		QualityLabel:    liveQualityLabel(profile),
		CurrentStream:   "Current stream: " + liveQualityLabel(profile) + ".",
		Manual:          profile,
		OneStream:       oneStream,
		OneStreamReason: oneStreamReason,
		Player:          selection,
		FullURL:         BasePath + "/live/" + url.PathEscape(selected.ID),
		Qualities:       liveQualityOptions(profile),
		ProfileChoices:  profiles,
		ProfileHint:     selection.ProfileHint,
		CameraLinks:     links,
	}
	viewer := h.kioskViewer(r)
	grid := liveGrid{
		Layout:         1,
		LayoutLabel:    liveLayoutLabels[1],
		LayoutValue:    "1",
		AutoLayout:     1,
		Panes:          []livePane{pane},
		Selected:       pane,
		PaneURL:        BasePath + "/live/pane",
		CSRF:           liveCSRF(r),
		Prior:          liveMaxTiles,
		Single:         true,
		Cameras:        links,
		Qualities:      liveQualityOptions(profile),
		ProfileChoices: profiles,
		ProfileHint:    selection.ProfileHint,
		NextURL:        BasePath + "/live/" + url.PathEscape(selected.ID),
		Preview:        h.preview,
		PreferSub:      isKioskRequest(r),
	}
	grid.Selected.KioskViewer = viewer
	pane.KioskViewer = viewer
	selection.KioskViewer = viewer
	for index := range grid.Panes {
		grid.Panes[index].KioskViewer = viewer
		if grid.Panes[index].Player != nil {
			grid.Panes[index].Player.KioskViewer = viewer
		}
	}
	applyKioskViewer(&grid, viewer)
	h.render(w, r, http.StatusOK, "live", pageData{
		Title:       "Live",
		Preview:     h.preview,
		KioskViewer: viewer,
		BodyClass:   "live-wall-page",
		Live: liveView{
			Cameras:     links,
			Selected:    selection,
			Grid:        &grid,
			Profile:     profile,
			ProfileName: selection.ProfileName,
			StatusURL:   selection.StatusURL,
		},
	})
}
