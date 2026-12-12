package live

import (
	"context"
	"errors"
	"log"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/node/logging"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (r *Runtime) readInstalledThemes() {
	generation := r.packages.themeGeneration.Add(1)
	r.async(func() {
		pruned, pruneErr := r.packages.profile.PruneInvalid(r.ctx)
		if len(pruned) > 0 {
			log.Printf("desktop themes: auto-uninstalled incompatible installed theme(s): %v", pruned)
		}
		installed, err := r.packages.profile.Installed(r.ctx)
		if err == nil && pruneErr != nil {
			err = pruneErr
		}
		r.enqueue(func(c *ui.Context) {
			if generation != r.packages.themeGeneration.Load() {
				return
			}
			// One invalid theme is reported without hiding the valid ones
			// read beside it.
			if err != nil {
				r.packageReport(c, err)
				if installed == nil {
					return
				}
			}
			r.packages.themes = map[string]theme.Snapshot{}
			var packages []*theme.Package
			for _, snapshot := range installed {
				// Retain only package metadata and digest; export reloads files from
				// disk on demand so installed theme assets do not stay pinned in heap.
				snapshot.Files = nil
				r.packages.themes[snapshot.Package.ID] = snapshot
				packages = append(packages, snapshot.Package)
			}
			theme.SetInstalled(packages)
			if r.App.Theme != "" && slices.Contains(pruned, r.App.Theme) {
				r.App.Theme = ""
			}
		})
	})
}

// watchThemePictures redraws the window when an installed theme picture
// it asked for has loaded, until the window closes.
func (r *Runtime) watchThemePictures() {
	r.nativeWindowResources = append(r.nativeWindowResources, nativeWindowResource{close: theme.WatchPictures(r.wake)})
}

func (r *Runtime) defaultThemeSourceID() string {
	root := r.localRuntime()
	if root.App != nil && root.App.ThemeSources != nil {
		if descriptors := root.App.ThemeSources.Descriptors(); len(descriptors) > 0 {
			return descriptors[0].ID
		}
		return ""
	}
	return "official"
}

func normalizedURLPort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return "443"
	case "http":
		return "80"
	default:
		return ""
	}
}

func sameOriginURL(target, base string) bool {
	target = strings.TrimSpace(target)
	base = strings.TrimSpace(base)
	if target == "" || base == "" {
		return false
	}
	u, err := url.Parse(target)
	if err != nil || u.Scheme == "" || u.Hostname() == "" || u.User != nil {
		return false
	}
	b, err := url.Parse(base)
	if err != nil || b.Scheme == "" || b.Hostname() == "" || b.User != nil {
		return false
	}
	return strings.EqualFold(u.Scheme, b.Scheme) &&
		strings.EqualFold(u.Hostname(), b.Hostname()) &&
		normalizedURLPort(u) == normalizedURLPort(b)
}

func (r *Runtime) themeMarketForSource(sourceID string) *theme.Market {
	root := r.localRuntime()
	state := root.packages
	if root.App != nil && root.App.ThemeSources != nil {
		if sourceID == "" {
			sourceID = root.defaultThemeSourceID()
		}
		if sourceID == "" {
			return nil
		}
		spec, ok := root.App.ThemeSources.Get(sourceID)
		if !ok || strings.TrimSpace(spec.CatalogURL) == "" {
			return nil
		}
		rev := root.App.ThemeSources.Revision()
		state.themeMarketsMu.Lock()
		defer state.themeMarketsMu.Unlock()
		if state.themeMarketsRev != rev {
			state.themeMarkets = map[string]*theme.Market{}
			state.themeMarketsRev = rev
		} else if state.themeMarkets == nil {
			state.themeMarkets = map[string]*theme.Market{}
		}
		if m, exists := state.themeMarkets[sourceID]; exists {
			return m
		}
		profile := state.profile
		if profile == nil && state.market != nil {
			profile = state.market.Profile
		}
		m := theme.NewMarket(profile)
		m.CatalogURL = spec.CatalogURL
		m.RawURL = strings.TrimSpace(spec.RawURL)
		m.Headers = spec.Headers
		state.themeMarkets[sourceID] = m
		return m
	}
	return state.market
}

func (r *Runtime) themeSourceHeaders(sourceID, targetURL string, ctx context.Context) (http.Header, error) {
	market := r.themeMarketForSource(sourceID)
	if market == nil || market.Headers == nil {
		return nil, nil
	}
	if !sameOriginURL(targetURL, market.CatalogURL) && !sameOriginURL(targetURL, market.RawURL) {
		return nil, nil
	}
	return market.Headers(ctx)
}

func (r *Runtime) themeCatalogView(sourceID string, refresh bool) ([]viewmodel.MarketTheme, bool, bool) {
	root := r.localRuntime()
	state := root.packages
	if sourceID == "" {
		sourceID = root.defaultThemeSourceID()
	}
	if state.themeSource != sourceID {
		state.themeSource = sourceID
		state.themeRead = false
		state.themeCatalog = theme.CatalogListing{}
	}
	if refresh || !state.themeRead {
		r.readThemeCatalogSource(sourceID, refresh)
	}
	loading := state.themeBusy["catalog"]
	return r.themeCatalogRowsFor(sourceID), loading, state.themeRead && !loading
}

func (r *Runtime) readThemeCatalog(force bool) {
	root := r.localRuntime()
	sourceID := root.packages.themeSource
	if sourceID == "" {
		sourceID = root.defaultThemeSourceID()
	}
	r.readThemeCatalogSource(sourceID, force)
}

func (r *Runtime) readThemeCatalogSource(sourceID string, force bool) {
	root := r.localRuntime()
	state := root.packages
	if state.themeBusy["catalog"] {
		return
	}
	market := r.themeMarketForSource(sourceID)
	if market == nil {
		state.themeRead = true
		state.themeCatalog = theme.CatalogListing{}
		return
	}
	state.themeBusy["catalog"] = true
	root.App.Settings.SetBusy(settings.BusyThemes, true)
	state.themeRead = true
	r.async(func() {
		listing, err := market.List(r.ctx, force)
		r.enqueue(func(c *ui.Context) {
			delete(state.themeBusy, "catalog")
			root.App.Settings.SetBusy(settings.BusyThemes, false)
			if state.themeSource != "" && state.themeSource != sourceID {
				r.readThemeCatalogSource(state.themeSource, false)
				return
			}
			if err != nil {
				kit.Fail(c, kit.Failed, "market_themes_failed", err)
				return
			}
			state.themeCatalog = listing
			if listing.Unavailable {
				kit.Toast(c, kit.Failed, i18n.T(c, "market_themes_failed"))
			} else if force {
				key := "appearance_up_to_date"
				for _, entry := range listing.Themes {
					if installed := theme.Find(entry.ID); installed.ID == entry.ID && entry.Newer(installed) {
						key = "appearance_updates_available"
						break
					}
				}
				kit.Toast(c, kit.Done, i18n.T(c, key))
			}
		})
	})
}

func (r *Runtime) themeCatalogRows() []viewmodel.MarketTheme {
	return r.themeCatalogRowsFor(r.localRuntime().packages.themeSource)
}

func (r *Runtime) themeCatalogRowsFor(sourceID string) []viewmodel.MarketTheme {
	listing := r.localRuntime().packages.themeCatalog
	market := r.themeMarketForSource(sourceID)
	rows := make([]viewmodel.MarketTheme, 0, len(listing.Themes))
	for _, entry := range listing.Themes {
		pkg := theme.Find(entry.ID)
		installed := pkg.ID == entry.ID
		var lightPreview, darkPreview string
		if market != nil {
			lightPreview = market.PreviewURL(listing.Commit, entry, "light")
			darkPreview = market.PreviewURL(listing.Commit, entry, "dark")
		}
		row := viewmodel.MarketTheme{
			ID:              entry.ID,
			Name:            entry.Name,
			Description:     stringValue(entry.Description),
			SourceID:        sourceID,
			LightPreviewURL: lightPreview,
			DarkPreviewURL:  darkPreview,
			Installed:       installed,
			Current:         installed && r.App.Theme == entry.ID,
		}
		if description := entry.DescriptionLocales[i18n.Match(r.packageLocale())]; description != "" {
			row.Description = description
		}
		for _, mode := range entry.Modes {
			row.Dark = row.Dark || mode == "dark"
			row.Light = row.Light || mode == "light"
		}
		if installed {
			row.Update = entry.Newer(pkg)
		}
		rows = append(rows, row)
	}
	for _, pkg := range theme.Packages() {
		if pkg == theme.Builtin {
			continue
		}
		present := false
		for _, row := range rows {
			present = present || row.ID == pkg.ID
		}
		if !present {
			rows = append(rows, viewmodel.MarketTheme{ID: pkg.ID, Name: pkg.Name, Description: pkg.Description, Dark: pkg.Dark != nil, Light: pkg.Light != nil, Installed: true, Current: r.App.Theme == pkg.ID})
		}
	}
	return rows
}

func (r *Runtime) installMarketTheme(sourceID, id string) {
	root := r.localRuntime()
	state := root.packages
	if state.themeBusy[id] {
		return
	}
	selection := state.themeCatalog.Selection(id)
	pkg := theme.Find(id)
	if pkg.ID == id && (selection == nil || !selection.Entry.Newer(pkg)) {
		root.App.Theme, root.App.Surfaces = id, pkg.Preset()
		return
	}
	if selection == nil {
		root.enqueue(func(c *ui.Context) { root.packageReport(c, errors.New("the immutable theme selection is unavailable")) })
		return
	}
	market := r.themeMarketForSource(sourceID)
	if market == nil {
		root.enqueue(func(c *ui.Context) { root.packageReport(c, errors.New("theme market source is unavailable")) })
		return
	}
	state.themeBusy[id] = true
	root.App.Settings.SetBusy(settings.BusyPackage+id, true)
	var expected *string
	if installed, exists := state.themes[id]; exists {
		value := installed.Digest
		expected = &value
	}
	root.async(func() {
		snapshot, err := market.Download(root.ctx, *selection)
		if err == nil {
			err = state.profile.Install(root.ctx, snapshot, expected)
		}
		root.enqueue(func(c *ui.Context) {
			delete(state.themeBusy, id)
			root.App.Settings.SetBusy(settings.BusyPackage+id, false)
			root.themeReport(c, err, "appearance_import_done", "appearance_save_failed", "appearance_save_uncertain")
		})
	})
}

func (r *Runtime) importTheme() {
	if r.attachments.native.PickFiles == nil {
		return
	}
	r.attachments.native.PickFiles(func(paths []string) {
		if len(paths) == 0 {
			return
		}
		selected := paths[0]
		r.async(func() {
			snapshot, err := theme.ReadSnapshot(r.ctx, selected)
			r.enqueue(func(c *ui.Context) {
				if err != nil {
					kit.Toast(c, kit.Failed, i18n.T(c, "appearance_import_invalid"))
					return
				}
				preview := &settings.ThemeImport{Package: snapshot.Package, Open: true}
				var expected *string
				if installed, exists := r.packages.themes[snapshot.Package.ID]; exists {
					value := installed.Digest
					expected = &value
				}
				preview.Install = func(done func(bool)) {
					r.async(func() {
						err := r.packages.profile.Install(r.ctx, snapshot, expected)
						r.enqueue(func(c *ui.Context) {
							r.themeReport(c, err, "appearance_import_done", "appearance_save_failed", "appearance_save_uncertain")
							done(err == nil)
						})
					})
				}
				r.App.Settings.AppearanceActions.Preview = preview
			})
		})
	})
}

func (r *Runtime) exportTheme(pkg *theme.Package) {
	snapshot, exists := r.packages.themes[pkg.ID]
	if !exists || r.attachments.native.SaveFile == nil {
		return
	}
	r.attachments.native.SaveFile(pkg.ID+".zip", func(path string) {
		if path == "" {
			return
		}
		r.async(func() {
			exportSnapshot := snapshot
			var err error
			if len(exportSnapshot.Files) == 0 {
				exportSnapshot, err = theme.ReadSnapshot(r.ctx, filepath.Join(r.packages.profile.Root, pkg.ID))
				if err == nil && exportSnapshot.Digest != snapshot.Digest {
					err = theme.ErrConflict
				}
			}
			if err == nil {
				var destination *downloadDestination
				destination, err = prepareDownloadDestination(path)
				if err == nil {
					defer destination.close()
					err = exportSnapshot.WriteZIP(destination.file)
					if err == nil {
						err = destination.publish(r.ctx)
					}
				}
			}
			r.enqueue(func(c *ui.Context) {
				r.themeReport(c, err, "appearance_export_done", "appearance_export_failed", "directory_outcome_unknown")
			})
		})
	})
}

func (r *Runtime) uninstallTheme(pkg *theme.Package, done func(bool)) {
	snapshot, exists := r.packages.themes[pkg.ID]
	if !exists {
		done(false)
		return
	}
	r.async(func() {
		err := r.packages.profile.Remove(r.ctx, pkg.ID, snapshot.Digest)
		r.enqueue(func(c *ui.Context) {
			if err == nil {
				if r.App.Theme == pkg.ID {
					r.App.Theme, r.App.Surfaces = "", theme.DefaultSurfaces
				}
			}
			r.themeReport(c, err, "appearance_removed", "appearance_remove_failed", "workspace_action_unknown")
			done(err == nil)
		})
	})
}

func (r *Runtime) themeReport(c *ui.Context, err error, succeeded, failed, unknown string) {
	if err == nil {
		kit.Toast(c, kit.Done, i18n.T(c, succeeded))
		return
	}
	original := err
	stage := theme.InstallStage(err)
	var existing *protocol.Fault
	switch {
	case errors.As(err, &existing) || errors.Is(err, context.Canceled):
	case stage == "download":
		err = fileActionFault(protocol.ErrorCodeUnavailable, "theme download failed")
	case errors.Is(err, theme.ErrConflict):
		err = fileActionFault(protocol.ErrorCodeRevisionConflict, "the installed theme changed")
	case errors.Is(err, theme.ErrPublication):
		err = fileActionFault(protocol.ErrorCodeOutcomeUnknown, "theme publication could not be confirmed")
	case errors.Is(err, os.ErrPermission):
		err = fileActionFault(protocol.ErrorCodePermissionDenied, "theme directory permission denied")
	case errors.Is(err, os.ErrNotExist):
		err = fileActionFault(protocol.ErrorCodeNotFound, "theme files do not exist")
	case stage == "validate_selection" || stage == "validate_manifest" || stage == "validate_snapshot" || stage == "verify_digest":
		err = fileActionFault(protocol.ErrorCodeInvalidRequest, "theme package validation failed")
	case stage != "":
		err = fileActionFault(protocol.ErrorCodeInternal, "theme installation failed")
	default:
		err = fileActionFault(protocol.ErrorCodeInvalidRequest, err.Error())
	}
	if stage == "" || errors.Is(original, context.Canceled) {
		r.reportKeys(c, err, failed, failed, unknown)
		return
	}
	outcome, key := outcomeKey(err, failed, failed, unknown)
	kit.Toast(c, outcome, i18n.T(c, key))
	reason := preferences.FileFailureReason(original)
	switch stage {
	case "validate_selection", "validate_manifest", "validate_snapshot":
		reason = "invalid_package"
	case "verify_digest":
		reason = "checksum_mismatch"
	case "download":
		reason = "source_unavailable"
		if errors.Is(original, context.DeadlineExceeded) {
			reason = "timeout"
		}
	}
	kit.RecordFailure("desktop", failed, outcome, err, logging.StackAttr(original), slog.String("stage", stage), slog.String("reason", reason))
}

func (r *Runtime) pickCustomBackground() {
	if r.attachments.native.PickFiles == nil {
		return
	}
	profileDir := filepath.Dir(r.packages.profile.Root)
	r.attachments.native.PickFiles(func(paths []string) {
		if len(paths) == 0 {
			return
		}
		selected := paths[0]
		r.packages.bgGen++
		gen := r.packages.bgGen
		r.async(func() {
			name, err := theme.ImportCustomBackground(r.ctx, profileDir, selected)
			r.enqueue(func(c *ui.Context) {
				if r.packages.bgGen != gen {
					return
				}
				if err != nil {
					kit.Toast(c, kit.Failed, i18n.T(c, "appearance_background_invalid"))
					return
				}
				bg := r.App.CustomBackground
				if bg.File == "" && bg.Opacity == 0 && !bg.AutoDim && bg.Dim == 0 {
					bg = theme.DefaultCustomBackground
				}
				bg.File = name
				r.App.CustomBackground = bg.Normalized()
				kit.Toast(c, kit.Done, i18n.T(c, "appearance_background_saved"))
			})
		})
	})
}

func (r *Runtime) clearCustomBackground() {
	r.packages.bgGen++
	r.App.CustomBackground.File = ""
	profileDir := filepath.Dir(r.packages.profile.Root)
	r.async(func() {
		theme.ClearCustomBackground(profileDir)
	})
}
