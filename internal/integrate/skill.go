package integrate

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/rigelcarbajal/qwe/internal/store"
)

// SkillFiles returns where the skill goes for each agent the user has.
func SkillFiles(home string) []string {
	var files []string
	for _, agent := range []string{".agents", ".claude", ".codex", ".cursor", ".gemini"} {
		if exists(filepath.Join(home, agent)) {
			files = append(files, filepath.Join(home, agent, "skills", "qwe", "SKILL.md"))
		}
	}
	return files
}

// SkillState compares an installed skill with the current one.
func SkillState(file, skill string) (installed, current bool) {
	data, err := os.ReadFile(file)
	installed = err == nil && strings.Contains(string(data), "\nname: qwe\n")
	return installed, string(data) == skill
}

// InstallSkill writes the skill, creating its folder.
func InstallSkill(file, skill string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil { //nolint:gosec // Agents must be able to read it.
		return err
	}
	return store.WriteFile(file, []byte(skill), 0o644)
}

// RemoveSkill deletes an installed skill, and its folder if nothing else is in it.
func RemoveSkill(file string) error {
	if installed, _ := SkillState(file, ""); !installed {
		return nil
	}
	if err := os.Remove(file); err != nil {
		return err
	}
	// Only succeeds when the folder is empty.
	_ = os.Remove(filepath.Dir(file))
	return nil
}
