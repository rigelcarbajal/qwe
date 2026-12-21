package workspace

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// checkName reports why a name cannot be given to a project or space.
func checkName(name string) error {
	reason := ""
	switch {
	case name == "":
		reason = "it is empty"
	case hidden(name):
		reason = "it starts with a dot"
	case strings.HasPrefix(name, "-"):
		reason = "it starts with a dash"
	case strings.Contains(name, "/"):
		reason = "it contains a slash"
	case allDigits(name):
		reason = "it has only digits, like a project number"
	case !utf8.ValidString(name), strings.ContainsFunc(name, unicode.IsControl):
		reason = "it has invalid characters"
	}
	if reason != "" {
		return fail(ErrUsage, "", "the name %q is not valid: %s", name, reason)
	}
	return nil
}

func allDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

// destination finds where a project goes: "space/", "name" or "space/name".
// An empty part keeps the given fallback.
func (st *state) destination(arg string, space *Space, name string) (*Space, string, error) {
	spaceName, projectName, hasSpace := strings.Cut(arg, "/")
	if !hasSpace {
		spaceName, projectName = "", arg
	}
	if hasSpace {
		var err error
		if space, err = st.space(spaceName); err != nil {
			return nil, "", err
		}
	}
	if projectName != "" {
		name = projectName
	}
	if space == nil {
		return nil, "", fail(ErrNotFound, "Run: qwe setup", "there is no default space")
	}
	if !space.Available {
		return nil, "", unavailable(space)
	}
	return space, name, checkName(name)
}
