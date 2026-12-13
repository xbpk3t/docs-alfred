package skx

import (
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// Severity distinguishes blocking errors from advisory warnings.
type Severity int

const (
	// Error fails the check.
	Error Severity = iota
	// Warning is printed but does not fail the check.
	Warning
)

func (s Severity) String() string {
	if s == Warning {
		return "warning"
	}
	return "error"
}

// Issue is one validation finding for a single prompt file.
type Issue struct {
	Path     string
	Message  string
	Severity Severity
}

// CheckResult aggregates validation findings across a directory.
type CheckResult struct {
	Issues   []Issue
	Files    int
	Errors   int
	Warnings int
}

// HasErrors reports whether any blocking issue was found.
func (r *CheckResult) HasErrors() bool { return r.Errors > 0 }

// h2Order is the fixed top-level schema. Optional sections may be omitted but
// never reordered.
var h2Order = []string{"task", "rules", "workflow", "output"}

// h3Allowed is the fixed sub-key set per top-level section. Workflow phases
// are free-form lowercase action names; verify is their optional last child.
var h3Allowed = map[string][]string{
	"task":   {"what", "is", "is not", "input"},
	"rules":  {"must", "must not"},
	"output": {"template", "struct", "hint"},
}

// CheckDir validates every *.md under dir: frontmatter, internal/dot
// consistency, the v2 section schema, no H1, body budget, pipeline references,
// duplicate/empty H2, and fence balance. Warnings do not fail the check;
// errors do.
func CheckDir(dir string) (*CheckResult, error) {
	idx, err := indexDir(dir)
	if err != nil {
		return nil, err
	}

	res := &CheckResult{Files: len(idx.entries)}
	for _, e := range idx.entries {
		if e.err != nil {
			res.Issues = append(res.Issues, Issue{Path: e.path, Message: e.err.Error(), Severity: Error})
			continue
		}
		res.Issues = append(res.Issues, checkPrompt(e.prompt, idx.routable)...)
	}
	for _, d := range idx.duplicates {
		res.Issues = append(res.Issues, Issue{
			Path:     d.shadowed,
			Message:  fmt.Sprintf("duplicate routing name %q: %s wins routing", d.name, d.winner),
			Severity: Warning,
		})
	}

	g, _ := buildGraph(idx)
	for _, cyc := range g.Cycles {
		if len(cyc) == 2 && cyc[0] == cyc[1] {
			continue // self-reference is reported per file
		}
		res.Issues = append(res.Issues, Issue{
			Path:     idx.routable[cyc[0]].Path,
			Message:  "pipeline cycle: " + strings.Join(cyc, " → "),
			Severity: Error,
		})
	}

	for _, iss := range res.Issues {
		if iss.Severity == Error {
			res.Errors++
		} else {
			res.Warnings++
		}
	}

	sort.SliceStable(res.Issues, func(i, j int) bool {
		if res.Issues[i].Path != res.Issues[j].Path {
			return res.Issues[i].Path < res.Issues[j].Path
		}
		if res.Issues[i].Severity != res.Issues[j].Severity {
			return res.Issues[i].Severity == Error
		}
		return res.Issues[i].Message < res.Issues[j].Message
	})
	return res, nil
}

// checkPrompt validates one already-parsed prompt. routable is the set of
// routing names that pipeline entries may reference.
func checkPrompt(p *Prompt, routable map[string]*Prompt) []Issue {
	var issues []Issue
	add := func(sev Severity, format string, a ...any) {
		issues = append(issues, Issue{Path: p.Path, Message: fmt.Sprintf(format, a...), Severity: sev})
	}

	for _, k := range p.UnknownKeys {
		add(Error, "unknown frontmatter key %q", k)
	}

	checkInternal(p, add)
	checkRole(p, add)
	checkPipeline(p, routable, add)
	checkMarkdown(p, add)

	return issues
}

// checkInternal enforces the one mechanical join between the dot filename
// convention and the machine-readable internal flag.
func checkInternal(p *Prompt, add func(Severity, string, ...any)) {
	dot := strings.HasPrefix(filepath.Base(p.Path), ".")
	if p.Internal != dot {
		add(Error, "internal: %t must match dot filename %q", p.Internal, filepath.Base(p.Path))
	}
}

func checkRole(p *Prompt, add func(Severity, string, ...any)) {
	switch p.Role {
	case "atom":
		if len(p.Pipeline) > 0 {
			add(Error, "atom must not declare pipeline")
		}
	case "composite":
		if len(p.Pipeline) == 0 {
			add(Error, "composite requires non-empty pipeline")
		}
	default:
		add(Error, "role must be atom|composite, got %q", p.Role)
	}
}

func checkPipeline(p *Prompt, routable map[string]*Prompt, add func(Severity, string, ...any)) {
	seen := map[string]bool{}
	for _, dep := range p.Pipeline {
		// Compare the resolved path, not the bare stem: a nested file whose
		// stem is shadowed references the winning file, not itself.
		if rp, ok := routable[dep]; ok && rp.Path == p.Path {
			add(Error, "pipeline includes itself")
		}
		if seen[dep] {
			add(Warning, "duplicate pipeline entry %q", dep)
		}
		seen[dep] = true
		if _, ok := routable[dep]; !ok {
			add(Error, "pipeline target %q has no routable prompt", dep)
		}
	}
}

func checkMarkdown(p *Prompt, add func(Severity, string, ...any)) {
	md := analyzeMarkdownFrom(p.Body, p.FrontmatterLines)
	for _, h := range md.H1 {
		add(Error, "H1 heading at line %d: %q", h.Line, h.Text)
	}
	for _, d := range md.DuplicateH2 {
		add(Warning, "duplicate H2 %q", d)
	}
	for _, e := range md.EmptyH2 {
		add(Warning, "empty H2 %q", e)
	}
	for _, f := range md.FenceIssues {
		add(Warning, "%s", f)
	}
	if md.Chars > BodyCharWarn {
		add(Warning, "body %d chars > %d", md.Chars, BodyCharWarn)
	}
	checkSchema(p, &md, add)
}

// mdSection is one H2 with its direct H3 children.
type mdSection struct {
	headings []Heading
	line     int
}

// checkSchema enforces the v2 section contract: lowercase English H2/H3 outside
// fenced templates, fixed H2 order, and the fixed H3 sub-key set per section.
func checkSchema(p *Prompt, md *MarkdownInfo, add func(Severity, string, ...any)) {
	sections, order := collectSections(md, add)
	for _, required := range []string{"task", "output"} {
		if sections[required] == nil {
			add(Error, "missing H2 %q", required)
		}
	}
	checkH2Order(order, sections, add)
	checkSectionSubkeys(sections, add)
	if s := sections["output"]; s != nil && !outputHasDelivery(p, s.line, md.Outline) {
		add(Error, "output missing **交付：** line")
	}
}

func collectSections(md *MarkdownInfo, add func(Severity, string, ...any)) (map[string]*mdSection, []string) {
	sections := map[string]*mdSection{}
	var order []string
	current := ""
	for _, h := range md.Outline {
		switch h.Level {
		case 2:
			if !slices.Contains(h2Order, h.Text) {
				add(Error, "unknown H2 %q at line %d", h.Text, h.Line)
			}
			current = h.Text
			order = append(order, h.Text)
			if sections[current] == nil {
				sections[current] = &mdSection{line: h.Line}
			}
		case 3:
			if current == "" {
				add(Error, "H3 %q at line %d appears before any H2", h.Text, h.Line)
				continue
			}
			if !isLowerHeading(h.Text) {
				add(Error, "heading must be lowercase English: %q at line %d", h.Text, h.Line)
			}
			if s := sections[current]; s != nil {
				s.headings = append(s.headings, h)
			}
		}
	}
	return sections, order
}

func checkH2Order(order []string, sections map[string]*mdSection, add func(Severity, string, ...any)) {
	last := -1
	for _, name := range order {
		i := slices.Index(h2Order, name)
		if i < 0 {
			continue
		}
		if i < last {
			add(Error, "H2 %q out of order at line %d", name, sections[name].line)
		}
		last = i
	}
}

func checkSectionSubkeys(sections map[string]*mdSection, add func(Severity, string, ...any)) {
	if s := sections["task"]; s != nil {
		checkSubkeys("task", s.headings, add)
	}
	if s := sections["rules"]; s != nil {
		checkSubkeys("rules", s.headings, add)
	}
	if s := sections["workflow"]; s != nil {
		checkWorkflowPhases(s.headings, add)
	}
	if s := sections["output"]; s != nil {
		checkSubkeys("output", s.headings, add)
		checkHintLast(s.headings, add)
	}
}

func checkWorkflowPhases(headings []Heading, add func(Severity, string, ...any)) {
	for i, h := range headings {
		if numberedHeading(h.Text) {
			add(Error, "workflow phase must be unnumbered: %q at line %d", h.Text, h.Line)
		}
		if h.Text == "verify" && i != len(headings)-1 {
			add(Error, "workflow ### verify must be the last heading")
		}
	}
}

func checkHintLast(headings []Heading, add func(Severity, string, ...any)) {
	for i, h := range headings {
		if h.Text == "hint" && i != len(headings)-1 {
			add(Error, "output ### hint must be last")
		}
	}
}

func checkSubkeys(sectionName string, headings []Heading, add func(Severity, string, ...any)) {
	allowed := h3Allowed[sectionName]
	for _, h := range headings {
		if !slices.Contains(allowed, h.Text) {
			add(Error, "H3 %q not allowed under %q at line %d", h.Text, sectionName, h.Line)
		}
	}
	switch sectionName {
	case "task":
		if !hasHeading(headings, "is") {
			add(Error, "task missing ### is")
		}
	case "rules":
		if !hasHeading(headings, "must") {
			add(Error, "rules missing ### must")
		}
	case "output":
		n := 0
		for _, h := range headings {
			if h.Text == "template" || h.Text == "struct" {
				n++
			}
		}
		if n != 1 {
			add(Error, "output must contain exactly one of ### template / ### struct")
		}
	}
	last := -1
	for _, h := range headings {
		i := slices.Index(allowed, h.Text)
		if i < 0 {
			continue
		}
		if i <= last {
			add(Error, "H3 %q out of order under %q at line %d", h.Text, sectionName, h.Line)
		}
		last = i
	}
}

func hasHeading(headings []Heading, text string) bool {
	for _, h := range headings {
		if h.Text == text {
			return true
		}
	}
	return false
}

// isLowerHeading accepts lowercase ASCII only: no uppercase, no CJK, no
// non-ASCII. Output templates are fenced and never reach this check.
func isLowerHeading(s string) bool {
	for _, r := range s {
		if r > 127 {
			return false
		}
		if r >= 'A' && r <= 'Z' {
			return false
		}
	}
	return true
}

func numberedHeading(s string) bool {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return i > 0 && i < len(s) && (s[i] == '.' || s[i] == ')')
}

// outputHasDelivery checks that the output section body contains the
// **交付：** line. Lines are body-relative; outline lines are file-relative.
func outputHasDelivery(p *Prompt, outLine int, outline []Heading) bool {
	bodyLines := strings.Split(p.Body, "\n")
	start := outLine - p.FrontmatterLines - 1
	if start < 0 || start >= len(bodyLines) {
		return false
	}
	end := len(bodyLines)
	for _, h := range outline {
		if h.Level == 2 && h.Line > outLine {
			end = h.Line - p.FrontmatterLines - 1
			break
		}
	}
	if end > len(bodyLines) {
		end = len(bodyLines)
	}
	if end <= start {
		return false
	}
	return strings.Contains(strings.Join(bodyLines[start:end], "\n"), "**交付：**")
}
