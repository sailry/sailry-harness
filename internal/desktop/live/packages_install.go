package live

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/node/plugins"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (r *Runtime) installGitPlugin(repository, revision, selectedPath string, done func(bool)) {
	source := protocol.PluginSkillsSource{Repository: strings.TrimSpace(repository), GitRef: optionalPackageText(revision), Path: optionalPackageText(selectedPath)}
	ctx, cancel := context.WithCancel(r.ctx)
	r.packages.downloadCancel = cancel
	r.packages.downloadGeneration++
	generation := r.packages.downloadGeneration
	r.async(func() {
		out, err := r.controller.Do(ctx, protocol.Command{Kind: "inspect_plugin_source", Data: protocol.CommandInspectPluginSourcePayload{Source: source}})
		selection, valid := detail[protocol.PluginCatalogSelection](out.Data)
		if err == nil && (!valid || out.Kind != "plugin_source") {
			err = errors.New("unexpected plugin source response")
		}
		if err == nil {
			err = r.ensureDesktopPackage(selection.Info)
		}
		r.enqueue(func(c *ui.Context) {
			if err == nil {
				err = ctx.Err()
			}
			cancel()
			if r.packages.downloadGeneration != generation {
				done(false)
				return
			}
			r.packages.downloadCancel = nil
			if errors.Is(err, context.Canceled) {
				done(false)
				return
			}
			if err != nil {
				r.packageReport(c, err)
				done(false)
				return
			}
			name := selection.Info.Summary.Name
			expected := r.packages.infos[name].Summary.Revision
			r.packageCommand(protocol.Command{Kind: "install_plugin_source", Data: protocol.CommandInstallPluginSourcePayload{Source: selection.Source, Path: selection.Path, Name: name, ExpectedRevision: expected}}, func(_ protocol.Output, ok bool) { done(ok) })
		})
	})
}

func (r *Runtime) uploadPackage(ctx context.Context, data []byte) (protocol.PluginUpload, error) {
	source, err := localSource(ctx, "", data, "application/octet-stream", plugins.MaxPackageBytes)
	if err != nil {
		return protocol.PluginUpload{}, err
	}
	defer source.reader.Close()
	return r.uploadPackageSource(ctx, source)
}

func (r *Runtime) uploadPackageSource(ctx context.Context, source localAttachmentSource) (protocol.PluginUpload, error) {
	out, err := r.controller.Do(ctx, protocol.Command{Kind: "upload_plugin", Data: protocol.PluginUploadSpec{Size: source.size, Revision: source.revision}})
	if err != nil {
		return protocol.PluginUpload{}, err
	}
	upload, valid := detail[protocol.PluginUpload](out.Data)
	if !valid || out.Kind != "plugin_upload" {
		return upload, errors.New("unexpected plugin upload response")
	}
	if err := r.controller.Upload(ctx, upload.Stream, source.size, source.revision, source.reader, nil); err != nil {
		r.cancelAttachmentStream(upload.Stream)
		return protocol.PluginUpload{}, err
	}
	return upload, nil
}

func (r *Runtime) installLocalPlugin(selectedPath, workingDirectory string, done func(bool)) {
	if !filepath.IsAbs(selectedPath) && workingDirectory == "" {
		if entry, exists := r.packages.catalog[selectedPath]; exists && entry.Bundled {
			revision := r.packages.infos[selectedPath].Summary.Revision
			r.async(func() {
				selection, err := r.inspectOfficialPackage(entry.ID, entry.Version)
				if err == nil {
					err = r.ensureDesktopPackage(selection.Info)
				}
				r.enqueue(func(c *ui.Context) {
					if err != nil {
						r.packageReport(c, err)
						done(false)
						return
					}
					mode := protocol.PluginInstallModeInstall
					if revision != 0 {
						mode = protocol.PluginInstallModeSwitch
					}
					r.packageCommand(protocol.Command{Kind: "install_catalog_plugin", Data: protocol.CommandInstallCatalogPluginPayload{Selection: selection, ExpectedRevision: revision, Mode: mode}}, func(_ protocol.Output, ok bool) { done(ok) })
				})
			})
			return
		}
	}
	r.async(func() {
		local, err := r.localPackage(selectedPath, workingDirectory)
		if err != nil && local.stream != (protocol.StreamID{}) {
			r.cancelAttachmentStream(local.stream)
		}
		r.enqueue(func(c *ui.Context) {
			if err != nil {
				r.packageReport(c, err)
				done(false)
				return
			}
			r.installPackageUpload(local, done)
		})
	})
}

// localPackage is a local directory or ZIP as the Node described its upload.
type localPackage struct {
	stream protocol.StreamID
	source protocol.PluginUploadSource
	info   protocol.PluginInfo
	// directory is the absolute directory the package was read from; empty
	// for an archive.
	directory string
}

// localPackage snapshots a local directory or ZIP, uploads it and has the
// Node describe it. It runs off the UI thread.
func (r *Runtime) localPackage(selectedPath, workingDirectory string) (localPackage, error) {
	data, format, kind, err := plugins.NewManager(filepath.Dir(filepath.Dir(r.Preferences.Path))).SnapshotSkills(r.ctx, selectedPath, workingDirectory)
	if err == nil && format != protocol.PluginSkillsArchiveFormatZip {
		err = errors.New("plugin packages require a directory or ZIP archive")
	}
	if err != nil {
		return localPackage{}, err
	}
	local := localPackage{source: kind}
	if kind == protocol.PluginUploadSourceDirectory {
		if !filepath.IsAbs(selectedPath) {
			selectedPath = filepath.Join(workingDirectory, selectedPath)
		}
		// A directory without an absolute path is installed and not remembered.
		local.directory, _ = filepath.Abs(selectedPath)
	}
	upload, err := r.uploadPackage(r.ctx, data)
	if err != nil {
		return localPackage{}, err
	}
	local.stream = upload.Stream
	out, err := r.controller.Do(r.ctx, protocol.Command{Kind: "inspect_plugin_upload", Data: protocol.CommandInspectPluginUploadPayload{Stream: upload.Stream}})
	var valid bool
	local.info, valid = detail[protocol.PluginInfo](out.Data)
	if err == nil && (!valid || out.Kind != "plugin") {
		err = errors.New("unexpected uploaded plugin response")
	}
	return local, err
}

// installPackageUpload installs an uploaded package and remembers the local
// directory it came from, which a later update check reads again.
func (r *Runtime) installPackageUpload(local localPackage, done func(bool)) {
	if err := r.ensureDesktopPackage(local.info); err != nil {
		r.async(func() { r.cancelAttachmentStream(local.stream) })
		r.enqueue(func(c *ui.Context) {
			r.packageReport(c, err)
			done(false)
		})
		return
	}
	name := local.info.Summary.Name
	r.packageCommand(protocol.Command{Kind: "install_plugin_upload", Data: protocol.CommandInstallPluginUploadPayload{Stream: local.stream, Source: local.source, Name: name, ExpectedRevision: r.packages.infos[name].Summary.Revision}}, func(out protocol.Output, ok bool) {
		if installed, valid := detail[protocol.PluginInfo](out.Data); ok && valid && local.directory != "" {
			r.Preferences.Data.RememberPluginDirectory(r.controller.Target(), installed.Summary.Name, preferences.Directory{
				Digest: installed.Summary.Digest, InstallRevision: installed.Summary.Revision, Path: local.directory,
			})
		}
		done(ok)
	})
}

// directoryUpdate snapshots the remembered local directory and asks its Node
// to assess the uploaded package. A missing directory leaves the report intact.
func (r *Runtime) directoryUpdate(report *protocol.PluginUpdatesReport, directory string) (*localPackage, error) {
	local, err := r.localPackage(directory, "")
	retained := false
	defer func() {
		if !retained && local.stream != (protocol.StreamID{}) {
			r.cancelAttachmentStream(local.stream)
		}
	}()
	if errors.Is(err, fs.ErrNotExist) || (local.stream == (protocol.StreamID{}) && faultCode(err) == protocol.ErrorCodeNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if local.directory == "" || local.info.Summary.Name != report.Current.Name {
		return nil, errors.New("plugin update has a different identity")
	}
	out, err := r.controller.Do(r.ctx, protocol.Command{Kind: "check_plugin_update", Data: protocol.CommandCheckPluginUpdatePayload{
		Name: report.Current.Name, ExpectedRevision: report.Current.Revision, Upload: &local.stream,
	}})
	if err != nil {
		return nil, err
	}
	verdict, valid := detail[protocol.PluginUpdatesReport](out.Data)
	if !valid || out.Kind != "plugin_update" || verdict.Current.Name != report.Current.Name || verdict.Current.Revision != report.Current.Revision {
		return nil, errors.New("unexpected uploaded plugin update response")
	}
	*report = verdict
	if !packageUpdateAvailable(verdict) {
		return nil, nil
	}
	retained = true
	return &local, nil
}

func (r *Runtime) chooseSkillSource(source int, done func(string)) {
	root := r.localRuntime()
	if source == 3 {
		if root.pickDirectory != nil {
			root.pickDirectory(func(path string) { root.enqueue(func(*ui.Context) { done(path) }) })
		}
		return
	}
	if root.attachments.native.PickFiles != nil {
		root.attachments.native.PickFiles(func(paths []string) {
			if len(paths) > 0 {
				root.enqueue(func(*ui.Context) { done(paths[0]) })
			}
		})
	}
}

type skillInstallation struct {
	source     *protocol.PluginSkillsResolved
	registry   *protocol.PluginSkillsRegistryResolved
	imported   *protocol.PluginSkillsImportDiscovery
	candidates []protocol.PluginSkillsCandidate
	operation  *skillSourceOperation
}

func (r *Runtime) installSkillSource(draft settings.SkillSourceDraft, done func(bool)) {
	r.cancelSkillSource()
	ctx, cancel := context.WithCancel(r.ctx)
	operation := &skillSourceOperation{ctx: ctx, cancel: cancel}
	r.packages.skillOperation = operation
	r.async(func() {
		discovery := skillInstallation{operation: operation}
		var err error
		if draft.Source <= 1 {
			repository := draft.Repository
			if draft.Source == 1 {
				repository = draft.Link
			}
			source := protocol.PluginSkillsSource{Repository: repository, GitRef: optionalPackageText(draft.Revision), Path: optionalPackageText(draft.Path)}
			var out protocol.Output
			out, err = r.controller.Do(ctx, protocol.Command{Kind: "discover_skills", Data: protocol.CommandDiscoverSkillsPayload{Source: source}})
			value, valid := detail[protocol.PluginSkillsDiscovery](out.Data)
			if err == nil && (!valid || out.Kind != "skill_discovery") {
				err = errors.New("unexpected skill discovery response")
			}
			discovery.source, discovery.candidates = &value.Source, value.Skills
		} else if draft.Source == 2 {
			var source *protocol.PluginSkillsRegistrySource
			source, err = plugins.RegistrySourceURL(draft.Link)
			if err == nil && source == nil {
				err = errors.New("a Skillhub URL is required")
			}
			if err == nil {
				var out protocol.Output
				out, err = r.controller.Do(ctx, protocol.Command{Kind: "discover_registry_skill", Data: protocol.CommandDiscoverRegistrySkillPayload{Source: *source}})
				value, valid := detail[protocol.PluginSkillsRegistryDiscovery](out.Data)
				if err == nil && (!valid || out.Kind != "registry_skill_discovery") {
					err = errors.New("unexpected registry skill response")
				}
				discovery.registry, discovery.candidates = &value.Source, value.Skills
			}
		} else {
			var data []byte
			var format protocol.PluginSkillsArchiveFormat
			var kind protocol.PluginUploadSource
			data, format, kind, err = plugins.NewManager(filepath.Dir(filepath.Dir(r.Preferences.Path))).SnapshotSkills(ctx, draft.Path, "")
			var upload protocol.PluginUpload
			if err == nil {
				upload, err = r.uploadPackage(ctx, data)
				if err == nil {
					operation.mu.Lock()
					operation.stream = upload.Stream
					operation.mu.Unlock()
				}
			}
			if err == nil {
				var out protocol.Output
				out, err = r.controller.Do(ctx, protocol.Command{Kind: "discover_skill_upload", Data: protocol.CommandDiscoverSkillUploadPayload{Stream: upload.Stream, Format: format, Source: kind}})
				value, valid := detail[protocol.PluginSkillsImportDiscovery](out.Data)
				if err == nil && (!valid || out.Kind != "skill_import_discovery") {
					err = errors.New("unexpected skill import response")
				}
				discovery.imported, discovery.candidates = &value, value.Skills
			}
		}
		r.enqueue(func(c *ui.Context) {
			if ctx.Err() != nil || r.packages.skillOperation != operation || r.packageOwner() != r {
				r.finishSkillSource(operation, false)
				done(false)
				return
			}
			if err != nil {
				r.finishSkillSource(operation, false)
				r.skillReport(c, err)
				done(false)
				return
			}
			r.chooseDiscoveredSkills(discovery, done)
		})
	})
}

func (r *Runtime) chooseDiscoveredSkills(discovery skillInstallation, done func(bool)) {
	if len(discovery.candidates) == 0 {
		r.finishSkillSource(discovery.operation, false)
		r.enqueue(func(c *ui.Context) { r.skillReport(c, errors.New("the source contains no skills")); done(false) })
		return
	}
	if len(discovery.candidates) == 1 {
		r.finishSkillSource(discovery.operation, true)
		r.installDiscoveredSkill(discovery, 0, "", done)
		return
	}
	selection := &settings.SkillSelection{Open: true, Cancel: func() { r.finishSkillSource(discovery.operation, false) }}
	locale := r.packageLocale()
	for _, candidate := range discovery.candidates {
		// The package identity stays on the source candidate for installation.
		selection.Candidates = append(selection.Candidates, settings.SkillCandidate{
			Name: localizedSkill(candidate.Skill, locale), Slug: candidate.Skill.Name,
			Description: strings.TrimSpace(candidate.Skill.Description),
		})
	}
	selection.Install = func(indices []int, finished func(bool)) {
		r.finishSkillSource(discovery.operation, true)
		r.installSkillBatch(discovery, indices, 0, finished)
	}
	r.App.Settings.PackageActions.Selection = selection
	done(true)
}

func (r *Runtime) installSkillBatch(discovery skillInstallation, indices []int, next int, done func(bool)) {
	if next == len(indices) {
		done(true)
		return
	}
	r.installDiscoveredSkill(discovery, indices[next], "", func(ok bool) {
		if !ok {
			done(false)
			return
		}
		r.installSkillBatch(discovery, indices, next+1, done)
	})
}

func (r *Runtime) installDiscoveredSkill(discovery skillInstallation, index int, existing string, done func(bool)) {
	if index < 0 || index >= len(discovery.candidates) {
		done(false)
		return
	}
	candidate := discovery.candidates[index]
	name := existing
	if name == "" {
		name = candidate.Name
	}
	revision := r.packages.infos[name].Summary.Revision
	command := protocol.Command{}
	switch {
	case discovery.source != nil:
		command = protocol.Command{Kind: "install_skill", Data: protocol.CommandInstallSkillPayload{Source: *discovery.source, Path: candidate.Path, Name: name, ExpectedRevision: revision}}
	case discovery.registry != nil:
		command = protocol.Command{Kind: "install_registry_skill", Data: protocol.CommandInstallRegistrySkillPayload{Source: *discovery.registry, Name: name, ExpectedRevision: revision}}
	case discovery.imported != nil:
		input := discovery.imported
		command = protocol.Command{Kind: "install_skill_upload", Data: protocol.CommandInstallSkillUploadPayload{Stream: input.Stream, Source: protocol.PluginSkillsImported{Digest: input.Digest, Path: candidate.Path, Kind: input.Kind}, Name: name, ExpectedRevision: revision}}
	}
	if command.Kind == "" {
		done(false)
		return
	}
	r.packageCommandReport(command, "skills_install_failed", func(_ protocol.Output, ok bool) { done(ok) })
}
