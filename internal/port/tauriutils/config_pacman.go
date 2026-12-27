package tauriutils

// PacmanConfig mirrors tauri-utils 2.11.1. Empty lists and an explicit
// epoch of zero must survive the configuration round trip.
type PacmanConfig struct {
	Pkgname         *string
	Pkgrel          *string
	Epoch           *uint32
	Maintainer      *string
	Depends         *[]string
	Optdepends      *[]string
	Provides        *[]string
	Conflicts       *[]string
	Replaces        *[]string
	Files           map[string]string
	DesktopTemplate *string
	Install         *string
	Changelog       *string
	Source          *[]string
}

var pacmanKeys = map[string]string{
	"pkgname":         "pkgname",
	"pkgrel":          "pkgrel",
	"epoch":           "epoch",
	"maintainer":      "maintainer",
	"depends":         "depends",
	"optdepends":      "optdepends",
	"provides":        "provides",
	"conflicts":       "conflicts",
	"replaces":        "replaces",
	"files":           "files",
	"desktopTemplate": "desktopTemplate",
	"install":         "install",
	"changelog":       "changelog",
	"source":          "source",
}

func decodePacmanConfig(v any) (*PacmanConfig, error) {
	m, err := serdeExpectObject(v)
	if err != nil {
		return nil, err
	}
	fm, err := serdeMatchFields(m, pacmanKeys, "`pkgname`, `pkgrel`, `epoch`, `maintainer`, `depends`, `optdepends`, `provides`, `conflicts`, `replaces`, `files`, `desktopTemplate`, `install`, `changelog`, `source`", true)
	if err != nil {
		return nil, err
	}
	out := &PacmanConfig{Files: map[string]string{}}
	if val, ok := fm["pkgname"]; ok {
		if out.Pkgname, err = serdeExpectOptString(val); err != nil {
			return nil, err
		}
	}
	if val, ok := fm["pkgrel"]; ok {
		if out.Pkgrel, err = serdeExpectOptString(val); err != nil {
			return nil, err
		}
	}
	if val, ok := fm["epoch"]; ok {
		if out.Epoch, err = serdeExpectOptU32(val); err != nil {
			return nil, err
		}
	}
	if val, ok := fm["maintainer"]; ok {
		if out.Maintainer, err = serdeExpectOptString(val); err != nil {
			return nil, err
		}
	}
	if val, ok := fm["depends"]; ok {
		if out.Depends, err = serdeExpectOptStringSlice(val); err != nil {
			return nil, err
		}
	}
	if val, ok := fm["optdepends"]; ok {
		if out.Optdepends, err = serdeExpectOptStringSlice(val); err != nil {
			return nil, err
		}
	}
	if val, ok := fm["provides"]; ok {
		if out.Provides, err = serdeExpectOptStringSlice(val); err != nil {
			return nil, err
		}
	}
	if val, ok := fm["conflicts"]; ok {
		if out.Conflicts, err = serdeExpectOptStringSlice(val); err != nil {
			return nil, err
		}
	}
	if val, ok := fm["replaces"]; ok {
		if out.Replaces, err = serdeExpectOptStringSlice(val); err != nil {
			return nil, err
		}
	}
	if val, ok := fm["files"]; ok {
		if out.Files, err = serdeExpectStringMap(val); err != nil {
			return nil, err
		}
	}
	if val, ok := fm["desktopTemplate"]; ok {
		if out.DesktopTemplate, err = serdeExpectOptString(val); err != nil {
			return nil, err
		}
	}
	if val, ok := fm["install"]; ok {
		if out.Install, err = serdeExpectOptString(val); err != nil {
			return nil, err
		}
	}
	if val, ok := fm["changelog"]; ok {
		if out.Changelog, err = serdeExpectOptString(val); err != nil {
			return nil, err
		}
	}
	if val, ok := fm["source"]; ok {
		if out.Source, err = serdeExpectOptStringSlice(val); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (c PacmanConfig) writeJSON(j *jsonBuf) {
	j.writeByte('{')
	first := true
	j.writeOptString(&first, "pkgname", c.Pkgname, true)
	j.writeOptString(&first, "pkgrel", c.Pkgrel, true)
	j.writeOptU32(&first, "epoch", c.Epoch, true)
	j.writeOptString(&first, "maintainer", c.Maintainer, true)
	j.writeOptStringSlice(&first, "depends", c.Depends, true)
	j.writeOptStringSlice(&first, "optdepends", c.Optdepends, true)
	j.writeOptStringSlice(&first, "provides", c.Provides, true)
	j.writeOptStringSlice(&first, "conflicts", c.Conflicts, true)
	j.writeOptStringSlice(&first, "replaces", c.Replaces, true)
	j.writeFieldPrefix(&first, "files")
	j.writeStringMapSorted(c.Files)
	j.writeOptString(&first, "desktopTemplate", c.DesktopTemplate, true)
	j.writeOptString(&first, "install", c.Install, true)
	j.writeOptString(&first, "changelog", c.Changelog, true)
	j.writeOptStringSlice(&first, "source", c.Source, true)
	j.writeByte('}')
}
