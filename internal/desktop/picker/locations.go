package picker

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
)

// The dialog is 1040 by 680 at most and 24 DIP clear of the window's edges.
// As it narrows, the Kind column, then the Modified column, then the sidebar
// give way to the names: under sidebarFrom the title moves over the header
// bar and the locations into its More menu. The window's least size, 760 by
// 560, leaves the names and the sizes.
const (
	kindFrom     = 960
	modifiedFrom = 860
	sidebarFrom  = 780
)

// group is a group of the host's locations: its i18n key, and the locations
// of the listing it holds.
type group struct {
	key   string
	items []Location
}

// title is a group's heading: its name, and for the first group of a remote
// host the host's name after it, so the sidebar says whose files these are
// without a line of its own. This device is not named.
func (s *State) title(c *ui.Context, g group, first bool) string {
	if first && s.o.Remote && s.o.Host != "" {
		return i18n.T(c, g.key) + " · " + s.o.Host
	}
	return i18n.T(c, g.key)
}

// groups are the locations as the sidebar lists them: the host's places, the
// directories of its registered projects, then its root and volumes; a group
// with nothing is left out. While no directory shows, the host's home is the
// one place, so a read that failed still leaves a way in. near is the path
// of the location that holds the directory shown, "" for none.
func (s *State) groups() (out []group, near string) {
	places, projects, devices := group{key: "directory_locations"}, group{key: "projects"}, group{key: "directory_devices"}
	for _, loc := range s.listing.Locations {
		if loc.Kind == "volume" || loc.Kind == "root" {
			devices.items = append(devices.items, loc)
		} else {
			places.items = append(places.items, loc)
		}
	}
	if !s.loaded && !s.o.BrowseOnly {
		places.items = []Location{{Kind: "home"}}
	}
	for _, loc := range s.o.Projects {
		projects.items = append(projects.items, Location{Kind: "project", Name: loc.Name, Path: loc.Path})
	}
	var all []Location
	for _, g := range []group{places, projects, devices} {
		if len(g.items) > 0 {
			out = append(out, g)
			all = append(all, g.items...)
		}
	}
	if s.loaded {
		near, _ = Nearest(s.listing, all)
	}
	return out, near
}

// placeName is a location's label: its own, or its kind's. A kind this build
// does not declare has no label, so its path stands for it.
func placeName(c *ui.Context, loc Location) string {
	if loc.Name != "" {
		return loc.Name
	}
	switch loc.Kind {
	case "home", "desktop", "documents", "downloads", "applications", "volume", "root":
		return i18n.T(c, "directory_"+loc.Kind)
	}
	return loc.Path
}

// glyph is a location's icon: its kind's, and a device's by its medium.
func glyph(loc Location) *ui.SVG {
	switch loc.Kind {
	case "home":
		return icons.House
	case "desktop":
		return icons.Monitor
	case "documents":
		return icons.FileText
	case "downloads":
		return icons.Download
	case "applications":
		return icons.Dashboard
	case "volume", "root":
		switch loc.Medium {
		case "external":
			return icons.MemoryStick
		case "network":
			return icons.Network
		}
		return icons.HardDrive
	}
	return icons.Folder
}

// kind is an entry's kind as the table shows and sorts it.
func kind(c *ui.Context, e Entry) string {
	key, extension := KindKey(e)
	if extension != "" {
		return i18n.T(c, key, "extension", extension)
	}
	return i18n.T(c, key)
}

func (s *State) changed() {
	if s.Changed != nil {
		s.Changed()
	}
}

// status counts the directories and files shown, and the hidden entries
// while they are not.
func (s *State) counts(c *ui.Context) string {
	dirs, files, hidden := 0, 0, 0
	for _, i := range s.rows {
		switch s.listing.Entries[i].Kind {
		case "directory":
			dirs++
		case "file":
			files++
		}
	}
	if !s.Hidden {
		for _, e := range s.listing.Entries {
			if strings.HasPrefix(e.Name, ".") {
				hidden++
			}
		}
	}
	text := i18n.T(c, "directory_counts", "directories", dirs, "files", files)
	if hidden > 0 {
		text = i18n.T(c, "directory_counts_hidden", "directories", dirs, "files", files, "hidden", hidden)
	}
	return text
}

// summary describes what Confirm would choose, including the tooltip path.
func (s *State) summary(c *ui.Context) (paths []string, icon *ui.SVG, text, path string) {
	paths = s.selection()
	icon = icons.File
	switch {
	case s.o.Mode == Directory:
		icon = icons.Folder
	case s.o.Mode == FileOrDirectory:
		icon = icons.Folder
		if sel := s.selected(); len(sel) == 1 && sel[0] < len(s.listing.Entries) && s.listing.Entries[sel[0]].Kind == "file" {
			icon = icons.File
		}
	case s.o.Mode == Entries && len(paths) == 1:
		if sel := s.selected(); len(sel) == 1 && sel[0] < len(s.listing.Entries) && s.listing.Entries[sel[0]].Dir() {
			icon = icons.Folder
		}
	}
	switch {
	case len(paths) == 1:
		text, path = paths[0], paths[0]
	case len(paths) > 1:
		text = i18n.T(c, "directory_selected_files", "count", len(paths))
	case s.loaded && s.o.Mode != Directory:
		text = i18n.T(c, "directory_nothing_selected")
	}
	return
}
