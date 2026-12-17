package cases

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const lifeMapStarterMarker = "<!-- starter-template -->"

const defaultLifeMapSchemaMD = `# Living Entity-Relationship Life Map Schema

This directory holds a human-readable, pointer-first Markdown graph of durable entities, relationships, and dated strategic decisions. Agents read ` + "`INDEX.md`" + ` and ` + "`decisions.md`" + ` before proposing or executing work so stale assumptions never create invalid Cases.

## Layout

- ` + "`INDEX.md`" + ` — concise top-level orientation across domains (keep short and current).
- ` + "`decisions.md`" + ` — chronological log of strategic decisions and pivots (` + "`## YYYY-MM-DD — <Title>`" + `).
- ` + "`entities/people/*.md`" + ` — key people, roles, context, and relationships.
- ` + "`entities/orgs/*.md`" + ` — companies, employers, vendors, and institutions.
- ` + "`entities/projects/*.md`" + ` — active, paused, pivoted, or retired initiatives.
- ` + "`entities/accounts/*.md`" + ` — financial, service, or legal accounts (pointers only; zero secrets).

## Entity Frontmatter (Loose, Domain-Agnostic)

` + "```yaml" + `
---
id: proj-example
kind: project        # person | org | project | account
name: Example Project
status: active       # active | paused | pivoted | retired | closed
updated_at: 2026-12-16
relations:
  - org:org-example
pointers:
  - ~/work/example
---
` + "```" + `

## Hard Rules

- Store pointers to local files, threads, or external IDs — never credentials, tokens, SSNs, card numbers, or protected health records.
- Update ` + "`updated_at`" + ` and ` + "`decisions.md`" + ` whenever a Case changes reality or reveals a pivot.
- Run ` + "`landline lifeline map lint`" + ` to validate frontmatter, duplicate IDs, and freshness.
`

const defaultLifeMapIndexMD = `# Life Map Index

` + lifeMapStarterMarker + `

Replace this starter template during onboarding with a concise summary of current priorities, active projects, key organizations, and open commitments grounded in local files and recent threads.
`

const defaultLifeMapDecisionsMD = `# Decisions & Pivots

` + lifeMapStarterMarker + `

Record dated strategic decisions and pivots here (` + "`## YYYY-MM-DD — <Decision>`" + `) with pointers to authoritative files or threads so agents never act on superseded plans.
`

// LifeMapEntity is one parsed Markdown entity under life-map/entities/<group>/*.md.
type LifeMapEntity struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"`
	Group     string   `json:"group"` // people | orgs | projects | accounts
	Name      string   `json:"name"`
	Status    string   `json:"status"`
	UpdatedAt string   `json:"updated_at"`
	Path      string   `json:"path"` // relative to life-map/
	Relations []string `json:"relations"`
	Pointers  []string `json:"pointers"`
	Summary   string   `json:"summary"`
}

// LifeMapReport is returned by InspectLifeMap, CLI `cases map status|lint`, and `GET /v1/cases/map`.
type LifeMapReport struct {
	Exists          bool                       `json:"exists"`
	Ready           bool                       `json:"ready"`
	Dir             string                     `json:"dir"`
	NewestUpdatedAt string                     `json:"newest_updated_at"`
	StaleDays       int                        `json:"stale_days"`
	Fresh           bool                       `json:"fresh"`
	IndexMD         string                     `json:"index_md"`
	DecisionsMD     string                     `json:"decisions_md"`
	DecisionsCount  int                        `json:"decisions_count"`
	Counts          map[string]int             `json:"counts"`
	Groups          map[string][]LifeMapEntity `json:"groups"`
	Warnings        []string                   `json:"warnings"`
	Errors          []string                   `json:"errors"`
}

// LifeMapDoc is returned by ReadLifeMapFile (`GET /v1/cases/map?path=...`).
type LifeMapDoc struct {
	Path    string        `json:"path"`
	Title   string        `json:"title"`
	Meta    LifeMapEntity `json:"meta"`
	Content string        `json:"content"`
	Body    string        `json:"body"`
}

// LifeMapMatch is one search hit from SearchLifeMap.
type LifeMapMatch struct {
	Path    string `json:"path"`
	Title   string `json:"title"`
	Group   string `json:"group,omitempty"`
	Snippet string `json:"snippet"`
}

var (
	reDecisionDate = regexp.MustCompile(`\b20\d{2}-\d{2}-\d{2}\b`)
	lifeMapGroups  = []string{"people", "orgs", "projects", "accounts"}
)

// InitLifeMap scaffolds life-map/ starter templates without overwriting existing user files.
func InitLifeMap(dir string) error {
	base := filepath.Join(ExpandDir(dir), "life-map")
	if err := os.MkdirAll(base, 0o700); err != nil {
		return err
	}
	for _, g := range lifeMapGroups {
		gdir := filepath.Join(base, "entities", g)
		if err := os.MkdirAll(gdir, 0o700); err != nil {
			return err
		}
		keep := filepath.Join(gdir, ".keep")
		if _, err := os.Stat(keep); os.IsNotExist(err) {
			_ = os.WriteFile(keep, []byte(""), 0o600)
		}
	}
	starters := map[string]string{
		"_schema.md":   defaultLifeMapSchemaMD,
		"INDEX.md":     defaultLifeMapIndexMD,
		"decisions.md": defaultLifeMapDecisionsMD,
	}
	for rel, content := range starters {
		p := filepath.Join(base, rel)
		if _, err := os.Stat(p); os.IsNotExist(err) {
			if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
				return err
			}
		}
	}
	return nil
}

// InspectLifeMap scans <dir>/life-map/, validates frontmatter/pointers/freshness, and returns a full report.
func InspectLifeMap(dir string) LifeMapReport {
	base := filepath.Join(ExpandDir(dir), "life-map")
	rep := LifeMapReport{
		Dir: base,
		Counts: map[string]int{
			"people":   0,
			"orgs":     0,
			"projects": 0,
			"accounts": 0,
			"total":    0,
		},
		Groups: map[string][]LifeMapEntity{
			"people":   {},
			"orgs":     {},
			"projects": {},
			"accounts": {},
		},
		Warnings: []string{},
		Errors:   []string{},
	}
	info, err := os.Stat(base)
	if err != nil || !info.IsDir() {
		rep.Errors = append(rep.Errors, "life-map directory does not exist")
		return rep
	}
	rep.Exists = true

	var newestTime time.Time
	nowUTC := time.Now().UTC()
	recordTime := func(t time.Time) {
		tu := t.UTC()
		if !tu.IsZero() && !tu.After(nowUTC) && tu.After(newestTime) {
			newestTime = tu
		}
	}

	// Read INDEX.md
	idxPath := filepath.Join(base, "INDEX.md")
	if b, err := os.ReadFile(idxPath); err != nil {
		rep.Errors = append(rep.Errors, "INDEX.md is missing")
	} else {
		rep.IndexMD = string(b)
		if strings.TrimSpace(rep.IndexMD) == "" || strings.Contains(rep.IndexMD, lifeMapStarterMarker) {
			rep.Errors = append(rep.Errors, "INDEX.md still contains starter template")
		} else if st, serr := os.Stat(idxPath); serr == nil {
			recordTime(st.ModTime())
		}
	}

	// Read decisions.md
	decPath := filepath.Join(base, "decisions.md")
	if b, err := os.ReadFile(decPath); err != nil {
		rep.Errors = append(rep.Errors, "decisions.md is missing")
	} else {
		rep.DecisionsMD = string(b)
		if strings.TrimSpace(rep.DecisionsMD) == "" || strings.Contains(rep.DecisionsMD, lifeMapStarterMarker) {
			rep.Errors = append(rep.Errors, "decisions.md still contains starter template")
		} else {
			dates := reDecisionDate.FindAllString(rep.DecisionsMD, -1)
			rep.DecisionsCount = len(dates)
			for _, ds := range dates {
				if pt, perr := ParseTime(ds); perr == nil {
					recordTime(pt)
				}
			}
			if rep.DecisionsCount == 0 {
				rep.Errors = append(rep.Errors, "decisions.md has no dated entries (YYYY-MM-DD)")
			}
			if st, serr := os.Stat(decPath); serr == nil {
				recordTime(st.ModTime())
			}
		}
	}

	// Scan entities/<group>/*.md
	seenIDs := map[string]string{}
	for _, g := range lifeMapGroups {
		matches, _ := filepath.Glob(filepath.Join(base, "entities", g, "*.md"))
		sort.Strings(matches)
		for _, full := range matches {
			rel, _ := filepath.Rel(base, full)
			rel = filepath.ToSlash(rel)
			raw, rerr := os.ReadFile(full)
			if rerr != nil {
				rep.Errors = append(rep.Errors, fmt.Sprintf("%s: read error: %v", rel, rerr))
				continue
			}
			ent, body, hasFM := parseEntityMarkdown(string(raw), g, rel)
			if !hasFM {
				rep.Errors = append(rep.Errors, fmt.Sprintf("%s: missing YAML frontmatter", rel))
			} else {
				missing := []string{}
				if ent.ID == "" {
					missing = append(missing, "id")
				}
				if ent.Kind == "" {
					missing = append(missing, "kind")
				}
				if ent.Name == "" {
					missing = append(missing, "name")
				}
				if ent.Status == "" {
					missing = append(missing, "status")
				}
				if ent.UpdatedAt == "" {
					missing = append(missing, "updated_at")
				}
				if len(missing) > 0 {
					rep.Errors = append(rep.Errors, fmt.Sprintf("%s: missing frontmatter field(s): %s", rel, strings.Join(missing, ", ")))
				}
			}
			if ent.ID != "" {
				if prev, dup := seenIDs[ent.ID]; dup {
					rep.Errors = append(rep.Errors, fmt.Sprintf("duplicate entity id %q in %s and %s", ent.ID, prev, rel))
				} else {
					seenIDs[ent.ID] = rel
				}
			}
			if ent.UpdatedAt != "" {
				if pt, perr := ParseTime(ent.UpdatedAt); perr == nil {
					recordTime(pt)
				} else {
					rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: unparseable updated_at %q", rel, ent.UpdatedAt))
				}
			} else if st, serr := os.Stat(full); serr == nil {
				recordTime(st.ModTime())
			}
			// Validate local filesystem pointers softly (skip URLs, thread IDs, and unmounted /Volumes).
			for _, ptr := range ent.Pointers {
				if warn := checkLifeMapPointer(ptr); warn != "" {
					rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s: %s", rel, warn))
				}
			}
			ent.Summary = summarizeMarkdownBody(body)
			rep.Groups[g] = append(rep.Groups[g], ent)
			rep.Counts[g]++
			rep.Counts["total"]++
		}
	}

	if rep.Counts["total"] == 0 {
		rep.Errors = append(rep.Errors, "no entity files found under life-map/entities/")
	}
	if !newestTime.IsZero() {
		rep.NewestUpdatedAt = Stamp(newestTime)
		days := int(time.Since(newestTime).Hours() / 24)
		if days < 0 {
			days = 0
		}
		rep.StaleDays = days
		rep.Fresh = days <= 30
		if !rep.Fresh {
			rep.Errors = append(rep.Errors, fmt.Sprintf("life-map is stale (%d days since last update; max 30 days)", days))
		}
	} else {
		rep.Fresh = false
	}

	rep.Ready = len(rep.Errors) == 0 && rep.Counts["total"] > 0 && rep.Fresh
	return rep
}

// ReadLifeMapFile reads a single Markdown file strictly confined inside <dir>/life-map/.
func ReadLifeMapFile(dir, relPath string) (*LifeMapDoc, error) {
	base := filepath.Join(ExpandDir(dir), "life-map")
	relPath = strings.TrimSpace(relPath)
	if relPath == "" {
		return nil, fmt.Errorf("path is required")
	}
	if filepath.IsAbs(relPath) || strings.Contains(relPath, "..") {
		return nil, fmt.Errorf("path must be relative inside life-map/")
	}
	cleanRel := filepath.Clean(relPath)
	if strings.HasPrefix(cleanRel, "..") || filepath.IsAbs(cleanRel) {
		return nil, fmt.Errorf("path escapes life-map/")
	}
	full := filepath.Join(base, cleanRel)
	absBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		absBase = base
	}
	absFull, err := filepath.EvalSymlinks(full)
	if err != nil {
		return nil, fmt.Errorf("life-map file %q not found", cleanRel)
	}
	if absFull != absBase && !strings.HasPrefix(absFull, absBase+string(os.PathSeparator)) {
		return nil, fmt.Errorf("path escapes life-map/")
	}
	raw, err := os.ReadFile(absFull)
	if err != nil {
		return nil, err
	}
	slashRel := filepath.ToSlash(cleanRel)
	group := ""
	if parts := strings.Split(slashRel, "/"); len(parts) >= 3 && parts[0] == "entities" {
		group = parts[1]
	}
	meta, body, _ := parseEntityMarkdown(string(raw), group, slashRel)
	title := firstNonEmpty(meta.Name, extractFirstHeading(body))
	if title == "" {
		title = filepath.Base(slashRel)
	}
	return &LifeMapDoc{
		Path:    slashRel,
		Title:   title,
		Meta:    meta,
		Content: string(raw),
		Body:    body,
	}, nil
}

// SearchLifeMap performs case-insensitive search across INDEX.md, decisions.md, and all entities.
func SearchLifeMap(dir, query string, limit int) []LifeMapMatch {
	base := filepath.Join(ExpandDir(dir), "life-map")
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	terms := strings.Fields(strings.ToLower(strings.TrimSpace(query)))
	out := []LifeMapMatch{}

	candidates := []struct {
		rel, group string
	}{
		{"INDEX.md", ""},
		{"decisions.md", ""},
	}
	for _, g := range lifeMapGroups {
		matches, _ := filepath.Glob(filepath.Join(base, "entities", g, "*.md"))
		sort.Strings(matches)
		for _, full := range matches {
			rel, _ := filepath.Rel(base, full)
			candidates = append(candidates, struct{ rel, group string }{filepath.ToSlash(rel), g})
		}
	}

	for _, cand := range candidates {
		raw, err := os.ReadFile(filepath.Join(base, cand.rel))
		if err != nil {
			continue
		}
		text := string(raw)
		lower := strings.ToLower(text)
		matched := true
		for _, t := range terms {
			if !strings.Contains(lower, t) {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		meta, body, _ := parseEntityMarkdown(text, cand.group, cand.rel)
		title := firstNonEmpty(meta.Name, extractFirstHeading(body))
		if title == "" {
			title = cand.rel
		}
		snippet := findSnippet(text, terms)
		out = append(out, LifeMapMatch{
			Path:    cand.rel,
			Title:   title,
			Group:   cand.group,
			Snippet: snippet,
		})
		if len(out) >= limit {
			break
		}
	}
	return out
}

// LifeMapHint returns a concise reality-check hint when a populated life-map exists in dir.
func LifeMapHint(dir string) string {
	base := filepath.Join(ExpandDir(dir), "life-map")
	idx, err := os.ReadFile(filepath.Join(base, "INDEX.md"))
	if err != nil || strings.Contains(string(idx), lifeMapStarterMarker) {
		return ""
	}
	return fmt.Sprintf("Reality-check this Case against %s/INDEX.md and %s/decisions.md before acting.", base, base)
}

func parseEntityMarkdown(raw, group, relPath string) (LifeMapEntity, string, bool) {
	ent := LifeMapEntity{
		Group:     group,
		Path:      relPath,
		Relations: []string{},
		Pointers:  []string{},
	}
	trimmed := strings.TrimLeft(raw, "\ufeff")
	if !strings.HasPrefix(trimmed, "---\n") && !strings.HasPrefix(trimmed, "---\r\n") {
		return ent, raw, false
	}
	rest := trimmed[4:]
	endIdx := strings.Index(rest, "\n---")
	if endIdx < 0 {
		return ent, raw, false
	}
	fm := rest[:endIdx]
	body := strings.TrimSpace(rest[endIdx+4:])
	if strings.HasPrefix(body, "\r") || strings.HasPrefix(body, "\n") {
		body = strings.TrimSpace(body)
	}

	var curList string
	sc := bufio.NewScanner(strings.NewReader(fm))
	for sc.Scan() {
		line := sc.Text()
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if strings.HasPrefix(t, "- ") {
			val := stripYAMLQuotes(strings.TrimSpace(strings.TrimPrefix(t, "- ")))
			if val == "" {
				continue
			}
			switch curList {
			case "relations":
				ent.Relations = append(ent.Relations, val)
			case "pointers":
				ent.Pointers = append(ent.Pointers, val)
			}
			continue
		}
		k, v, ok := splitKV(t)
		if !ok {
			continue
		}
		curList = ""
		v = stripYAMLQuotes(v)
		switch strings.ToLower(k) {
		case "id":
			ent.ID = v
		case "kind":
			ent.Kind = strings.ToLower(v)
		case "name", "title":
			ent.Name = v
		case "status":
			ent.Status = strings.ToLower(v)
		case "updated_at":
			ent.UpdatedAt = v
		case "relations":
			if v == "" {
				curList = "relations"
			} else {
				ent.Relations = append(ent.Relations, parseInlineYAMLList(v)...)
			}
		case "pointers":
			if v == "" {
				curList = "pointers"
			} else {
				ent.Pointers = append(ent.Pointers, parseInlineYAMLList(v)...)
			}
		}
	}
	return ent, body, true
}

func parseInlineYAMLList(v string) []string {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "[")
	v = strings.TrimSuffix(v, "]")
	out := []string{}
	for _, part := range strings.Split(v, ",") {
		if p := stripYAMLQuotes(strings.TrimSpace(part)); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func checkLifeMapPointer(ptr string) string {
	ptr = strings.TrimSpace(ptr)
	if ptr == "" {
		return ""
	}
	// Only check obvious local filesystem paths (starting with ~/ or /).
	if !strings.HasPrefix(ptr, "~/") && !strings.HasPrefix(ptr, "/") {
		return ""
	}
	// Strip optional trailing description (e.g. "~/work/foo — notes").
	tok := strings.Fields(ptr)[0]
	if strings.HasPrefix(tok, "/Volumes/") && !IsBackupDestMounted(tok) {
		return "" // unmounted external volume is normal; do not fail lint
	}
	expanded := ExpandDir(tok)
	if _, err := os.Stat(expanded); err != nil {
		return fmt.Sprintf("pointer path not found: %s", tok)
	}
	return ""
}

func extractFirstHeading(body string) string {
	sc := bufio.NewScanner(strings.NewReader(body))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "#") {
			return strings.TrimSpace(strings.TrimLeft(line, "#"))
		}
	}
	return ""
}

func summarizeMarkdownBody(body string) string {
	sc := bufio.NewScanner(strings.NewReader(body))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "<!--") {
			continue
		}
		line = strings.TrimPrefix(line, "- ")
		if len(line) > 160 {
			return line[:160] + "..."
		}
		return line
	}
	return ""
}

func findSnippet(text string, terms []string) string {
	if len(terms) == 0 {
		return summarizeMarkdownBody(text)
	}
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line == "---" {
			continue
		}
		low := strings.ToLower(line)
		for _, t := range terms {
			if strings.Contains(low, t) {
				if len(line) > 180 {
					return line[:180] + "..."
				}
				return line
			}
		}
	}
	return summarizeMarkdownBody(text)
}

// AddLifeMapEntity writes a validated entity card under life-map/entities/<group>/<slug>.md,
// initializes INDEX.md from the starter template if still unpopulated, and optionally records
// a dated decision in life-map/decisions.md.
func AddLifeMapEntity(dir, kind, id, name, status, summary, decision string) (string, error) {
	dir = ExpandDir(dir)
	if err := InitLifeMap(dir); err != nil {
		return "", err
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	group := ""
	normKind := ""
	switch kind {
	case "person", "people":
		group, normKind = "people", "person"
	case "org", "orgs", "organization":
		group, normKind = "orgs", "org"
	case "project", "projects":
		group, normKind = "projects", "project"
	case "account", "accounts":
		group, normKind = "accounts", "account"
	default:
		return "", fmt.Errorf("invalid kind %q (use person|org|project|account)", kind)
	}
	id = strings.TrimSpace(id)
	name = strings.TrimSpace(name)
	if id == "" || name == "" {
		return "", fmt.Errorf("id and name are required")
	}
	slug := sanitizeLifeMapSlug(id)
	if slug == "" {
		return "", fmt.Errorf("invalid entity id %q", id)
	}
	if strings.TrimSpace(status) == "" {
		status = "active"
	}
	if strings.TrimSpace(summary) == "" {
		summary = name + " (" + normKind + ", status: " + status + ")."
	}
	today := time.Now().UTC().Format("2006-01-02")
	base := filepath.Join(dir, "life-map")
	rel := filepath.ToSlash(filepath.Join("entities", group, slug+".md"))
	full := filepath.Join(base, rel)
	content := fmt.Sprintf("---\nid: %s\nkind: %s\nname: %s\nstatus: %s\nupdated_at: %s\n---\n\n# %s\n\n%s\n",
		id, normKind, name, status, today, name, strings.TrimSpace(summary))
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		return "", err
	}

	idxPath := filepath.Join(base, "INDEX.md")
	if b, err := os.ReadFile(idxPath); err == nil && strings.Contains(string(b), lifeMapStarterMarker) {
		idxBody := fmt.Sprintf("# Life Map Index\n\nUpdated: %s\n\n## Active Entities\n\n- `%s` — %s (`%s`)\n", today, id, name, rel)
		_ = os.WriteFile(idxPath, []byte(idxBody), 0o600)
	}

	decision = strings.TrimSpace(decision)
	if decision != "" {
		decPath := filepath.Join(base, "decisions.md")
		entry := fmt.Sprintf("## %s — %s\nStatus: active\nEntity: %s\n", today, decision, id)
		b, err := os.ReadFile(decPath)
		if err != nil || strings.Contains(string(b), lifeMapStarterMarker) {
			_ = os.WriteFile(decPath, []byte("# Decisions & Pivots\n\n"+entry), 0o600)
		} else if !strings.Contains(string(b), decision) {
			txt := strings.TrimRight(string(b), "\n") + "\n\n" + entry
			_ = os.WriteFile(decPath, []byte(txt), 0o600)
		}
	}
	return rel, nil
}

func sanitizeLifeMapSlug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' || r == '/' || r == ':' {
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-_")
}
