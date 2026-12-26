package ai

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"
)

// Skill is an app-owned instruction pack (Agent Skills layout): a folder with
// SKILL.md (frontmatter name + description, then instructions) and optional
// reference files. Skills are embedded in the binary and added to the system
// prompt of the tasks that declare them, so they work the same on every
// provider.
type Skill struct {
	Name        string
	Description string
	Body        string
	References  []SkillFile
}

// SkillFile is a reference file shipped with a skill.
type SkillFile struct {
	Name    string
	Content string
}

// Skills is a loaded skill set.
type Skills map[string]Skill

var skillName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// LoadSkills reads every <root>/<name>/SKILL.md in fsys.
func LoadSkills(fsys fs.FS, root string) (Skills, error) {
	dirs, err := fs.ReadDir(fsys, root)
	if err != nil {
		return nil, err
	}
	out := Skills{}
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		dir := path.Join(root, d.Name())
		raw, err := fs.ReadFile(fsys, path.Join(dir, "SKILL.md"))
		if err != nil {
			return nil, fmt.Errorf("skill %s: %w", d.Name(), err)
		}
		s, err := parseSkill(string(raw))
		if err != nil {
			return nil, fmt.Errorf("skill %s: %w", d.Name(), err)
		}
		if s.Name != d.Name() {
			return nil, fmt.Errorf("skill %s: frontmatter name %q must match the folder name", d.Name(), s.Name)
		}
		files, err := fs.ReadDir(fsys, dir)
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			if f.IsDir() || f.Name() == "SKILL.md" {
				continue
			}
			content, err := fs.ReadFile(fsys, path.Join(dir, f.Name()))
			if err != nil {
				return nil, err
			}
			s.References = append(s.References, SkillFile{Name: f.Name(), Content: strings.TrimSpace(string(content))})
		}
		sort.Slice(s.References, func(i, j int) bool { return s.References[i].Name < s.References[j].Name })
		out[s.Name] = s
	}
	return out, nil
}

func parseSkill(raw string) (Skill, error) {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	rest, ok := strings.CutPrefix(raw, "---\n")
	if !ok {
		return Skill{}, fmt.Errorf("SKILL.md must start with --- frontmatter")
	}
	front, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return Skill{}, fmt.Errorf("SKILL.md frontmatter is not closed with ---")
	}
	var s Skill
	for line := range strings.SplitSeq(front, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"`)
		switch strings.TrimSpace(k) {
		case "name":
			s.Name = v
		case "description":
			s.Description = v
		}
	}
	if !skillName.MatchString(s.Name) {
		return Skill{}, fmt.Errorf("name %q must be lowercase words joined by hyphens", s.Name)
	}
	if s.Description == "" {
		return Skill{}, fmt.Errorf("description is required")
	}
	s.Body = strings.TrimSpace(body)
	return s, nil
}

// Pick returns the named skills in order, failing on an unknown name.
func (all Skills) Pick(names ...string) ([]Skill, error) {
	out := make([]Skill, 0, len(names))
	for _, n := range names {
		s, ok := all[n]
		if !ok {
			return nil, fmt.Errorf("unknown skill %q", n)
		}
		out = append(out, s)
	}
	return out, nil
}

// SystemPrompt joins base instructions with the skills' text.
func SystemPrompt(base string, skills []Skill) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(base))
	if len(skills) == 0 {
		return b.String()
	}
	b.WriteString("\n\n# Skills\n\nThe skills below are loaded for this task. Follow their instructions; where they conflict with the task instructions above, the task instructions win.\n")
	for _, s := range skills {
		fmt.Fprintf(&b, "\n<skill name=%q>\n<description>%s</description>\n\n%s\n", s.Name, s.Description, s.Body)
		for _, r := range s.References {
			fmt.Fprintf(&b, "\n<reference file=%q>\n%s\n</reference>\n", r.Name, r.Content)
		}
		b.WriteString("</skill>\n")
	}
	return b.String()
}
