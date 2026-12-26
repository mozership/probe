package report

import (
	"fmt"
	"html"
	"io"
	"iter"
	"strings"
)

// WriteMarkdown writes the report as a Markdown page: a summary line, a table
// of jobs, a table of the response times of the repeated steps, a table of
// how they changed from the baseline when there is one, and a section
// for every failed step with its test, the reason it failed, and the request
// and response. The page is meant to be read as is, for example as a GitHub
// job summary or by a coding agent.
func (r *Report) WriteMarkdown(w io.Writer) error {
	_, err := io.WriteString(w, r.markdown(true))
	return err
}

// markdown renders the page. Without payloads, failed steps leave out their
// request and response, which is what keeps a page with large responses
// within a size limit.
func (r *Report) markdown(payloads bool) string {
	page, _ := r.markdownWithCuts(payloads)
	return page
}

// markdownWithCuts renders the page and also returns the offsets where it
// can be cut short without leaving a block half written: before the job
// table, before the response times, before the comparison to the baseline,
// before the failures heading, and before
// each failure section. They are recorded while rendering rather than
// searched for afterwards, because a test or a message can itself contain a
// line that looks like a heading.
func (r *Report) markdownWithCuts(payloads bool) (string, []int) {
	var p markdownPage
	p.writeSummary(r)
	p.writeJobs(r)
	p.writeLatencies(r)
	p.writeLatencyComparison(r)
	p.writeMutations(r)
	p.writeResponseChanges(r)
	p.writeFailures(r, payloads)

	// Every block ends in a blank line; the page itself ends in one newline.
	return strings.TrimRight(p.b.String(), "\n") + "\n", p.cuts
}

// markdownPage is a page being rendered, and the offsets where it can be
// cut short. Each write* method adds a section, or nothing when the report
// has nothing for it.
type markdownPage struct {
	b    strings.Builder
	cuts []int
}

// cut records that the page can be cut short here.
func (p *markdownPage) cut() {
	p.cuts = append(p.cuts, p.b.Len())
}

// steps goes through the steps of every job, each with its job.
func (r *Report) steps() iter.Seq2[Job, Step] {
	return func(yield func(Job, Step) bool) {
		for _, job := range r.Jobs {
			for _, st := range job.Steps {
				if !yield(job, st) {
					return
				}
			}
		}
	}
}

func (p *markdownPage) writeSummary(r *Report) {
	fmt.Fprintf(&p.b, "# %s\n\n", r.Name)
	if r.Description != "" {
		fmt.Fprintf(&p.b, "%s\n\n", strings.TrimSpace(r.Description))
	}

	fmt.Fprintf(&p.b, "**%s** in %.2fs. Jobs: %s. Steps: %s.\n\n",
		markdownStatus(r.Status), msToSec(r.DurationMs),
		countPhrase(r.Summary.Jobs), countPhrase(r.Summary.Steps))
	if partial := r.Partial(); partial != "" {
		fmt.Fprintf(&p.b, "%s.\n\n", markdownCell(partial))
	}
}

func (p *markdownPage) writeJobs(r *Report) {
	p.cut()
	p.b.WriteString("| Job | Status | Steps | Duration |\n")
	p.b.WriteString("|---|---|---|---|\n")
	for _, job := range r.Jobs {
		var passed int
		for _, st := range job.Steps {
			if st.Status == Passed {
				passed++
			}
		}
		fmt.Fprintf(&p.b, "| %s | %s | %d/%d | %.2fs |\n",
			markdownCell(job.Name), job.Status, passed, len(job.Steps), msToSec(job.DurationMs))
	}
}

// writeLatencies writes the response times of the repeated steps.
func (p *markdownPage) writeLatencies(r *Report) {
	started := false
	for job, st := range r.steps() {
		if st.Repeat == nil || st.Repeat.Latency == nil {
			continue
		}
		if !started {
			p.cut()
			p.b.WriteString("\n## Response Times\n\n")
			p.b.WriteString("| Job | Step | Runs | Min | p50 | p90 | p95 | p99 | Max |\n")
			p.b.WriteString("|---|---|---|---|---|---|---|---|---|\n")
			started = true
		}
		l := st.Repeat.Latency
		fmt.Fprintf(&p.b, "| %s | %d. %s | %d | %s | %s | %s | %s | %s | %s |\n",
			markdownCell(job.Name), st.Index, markdownCell(st.Name), l.Count,
			FormatMs(l.MinMs), FormatMs(l.P50Ms), FormatMs(l.P90Ms),
			FormatMs(l.P95Ms), FormatMs(l.P99Ms), FormatMs(l.MaxMs))
	}
}

// writeLatencyComparison writes how the response times of the repeated
// steps changed from the baseline, when there is one.
func (p *markdownPage) writeLatencyComparison(r *Report) {
	if r.Baseline == nil {
		return
	}
	started := false
	for job, st := range r.steps() {
		if st.Repeat == nil || st.Repeat.Latency == nil {
			continue
		}
		if !started {
			p.cut()
			p.b.WriteString("\n## Compared to the Baseline\n\n")
			fmt.Fprintf(&p.b, "%s, before → now.\n\n", baselinePhrase(r.Baseline))
			p.b.WriteString("| Job | Step | Runs | p50 | p95 | p99 | Success |\n")
			p.b.WriteString("|---|---|---|---|---|---|---|\n")
			started = true
		}
		fmt.Fprintf(&p.b, "| %s | %d. %s | %s |\n",
			markdownCell(job.Name), st.Index, markdownCell(st.Name),
			strings.Join(comparison(st.Repeat), " | "))
	}
}

// writeMutations writes what the tests let through of the changes made to
// the responses.
func (p *markdownPage) writeMutations(r *Report) {
	started := false
	for job, st := range r.steps() {
		mu := st.Mutation
		if mu == nil {
			continue
		}
		if !started {
			p.cut()
			p.b.WriteString("\n## What the Tests Let Through\n\n")
			p.b.WriteString("Each response a test held for was changed one place at a time, and the test evaluated again.\n\n")
			p.b.WriteString("| Job | Step | Let through | Changes let through | Not read |\n")
			p.b.WriteString("|---|---|---|---|---|\n")
			started = true
		}
		var changes []string
		for _, s := range mu.Survivors {
			// A change masked holds <redacted>, which Markdown would
			// take for a tag and leave out.
			changes = append(changes, codeSpan(s.Path)+" "+html.EscapeString(s.Change))
		}
		// When not every change was made, the count says so: a test
		// that let none through has not been shown to notice them all.
		count := fmt.Sprintf("%d of %d", len(mu.Survivors), mu.Read)
		if mu.Untried > 0 {
			count += fmt.Sprintf(" (%d more not tried)", mu.Untried)
		}
		fmt.Fprintf(&p.b, "| %s | %d. %s | %s | %s | %s |\n",
			markdownCell(job.Name), st.Index, markdownCell(st.Name),
			count, markdownCell(strings.Join(changes, ", ")),
			markdownCell(strings.Join(codeSpans(mu.Unread), ", ")))
	}
}

// writeResponseChanges writes the responses compared with the baseline's:
// those that differ, in a table, and how many are as the baseline's.
func (p *markdownPage) writeResponseChanges(r *Report) {
	compared, same := 0, 0
	for job, st := range r.steps() {
		c := st.Baseline
		if c == nil {
			continue
		}
		if compared == 0 {
			p.cut()
			p.b.WriteString("\n## What Changed Since the Baseline\n\n")
		}
		compared++
		if len(c.Differences) == 0 {
			same++
			continue
		}
		if compared-same == 1 {
			p.b.WriteString("| Job | Step | Differences |\n")
			p.b.WriteString("|---|---|---|\n")
		}
		var diffs []string
		for _, d := range c.Differences {
			// The change holds values of the response, which are shown
			// as they are, masks too, rather than read as Markdown.
			diffs = append(diffs, codeSpan(d.Path)+" "+codeSpan(d.Change))
		}
		fmt.Fprintf(&p.b, "| %s | %d. %s | %s |\n",
			markdownCell(job.Name), st.Index, markdownCell(st.Name),
			markdownCell(strings.Join(diffs, ", ")))
	}
	if compared == 0 {
		return
	}
	if compared > same {
		p.b.WriteString("\n")
	}
	fmt.Fprintf(&p.b, "%d of %d responses compared are as the baseline's.\n", same, compared)
}

// writeFailures writes a section for each step, repeat test and baseline
// test that failed.
func (p *markdownPage) writeFailures(r *Report, payloads bool) {
	started := false
	failure := func() {
		if !started {
			p.cut()
			p.b.WriteString("\n## Failures\n\n")
			started = true
		}
		p.cut()
	}
	for _, job := range r.Jobs {
		for _, st := range job.Steps {
			if st.Status != Failed {
				continue
			}
			failure()
			writeMarkdownFailure(&p.b, job, st, payloads)
		}
		if rt := job.RepeatTest; rt != nil && rt.Status == Failed {
			failure()
			writeMarkdownRepeatTestFailure(&p.b, job, "repeat test", rt)
		}
		if rt := job.BaselineTest; rt != nil && rt.Status == Failed {
			failure()
			writeMarkdownRepeatTestFailure(&p.b, job, "baseline test", rt)
		}
	}
}

func writeMarkdownFailure(b *strings.Builder, job Job, st Step, payloads bool) {
	fmt.Fprintf(b, "### %s / %d. %s\n\n", job.Name, st.Index, st.Name)

	if st.Failure != nil {
		fmt.Fprintf(b, "%s: %s\n\n", st.Failure.Kind, st.Failure.Message)
		for _, v := range st.Failure.Violations {
			fmt.Fprintf(b, "- %s\n", v)
		}
		if len(st.Failure.Violations) > 0 {
			b.WriteString("\n")
		}
	}
	if st.Repeat != nil {
		fmt.Fprintf(b, "%d of %d iterations succeeded.\n\n", st.Repeat.Success, st.Repeat.Total)
	}
	if st.Test != "" {
		writeFence(b, "", st.Test)
	}
	if st.Failure == nil || !payloads {
		return
	}
	for _, part := range []struct {
		label string
		data  map[string]any
	}{
		{"Request", st.Failure.Request},
		{"Response", st.Failure.Response},
	} {
		if part.data == nil {
			continue
		}
		fmt.Fprintf(b, "<details><summary>%s</summary>\n\n", part.label)
		writeFence(b, "json", indentJSON(part.data))
		b.WriteString("</details>\n\n")
	}
}

// writeMarkdownRepeatTestFailure writes the section of a job whose test over
// its runs, or against the run compared to, failed, named by label: the
// reason, then the test.
func writeMarkdownRepeatTestFailure(b *strings.Builder, job Job, label string, rt *RepeatTest) {
	fmt.Fprintf(b, "### %s / %s\n\n", job.Name, label)
	if rt.Failure != nil {
		fmt.Fprintf(b, "%s: %s\n\n", rt.Failure.Kind, rt.Failure.Message)
	}
	writeFence(b, "", rt.Test)
}

// writeFence writes content in a fenced code block whose fence is longer than
// any backtick run inside it, so the content cannot close the block early.
func writeFence(b *strings.Builder, lang, content string) {
	fence := "```"
	for strings.Contains(content, fence) {
		fence += "`"
	}
	fmt.Fprintf(b, "%s%s\n%s\n%s\n\n", fence, lang, strings.TrimRight(content, "\n"), fence)
}

func markdownStatus(status string) string {
	if status == Failed {
		return "Failed"
	}
	return "Passed"
}

// countPhrase renders a tally such as "3 total, 2 passed, 1 failed", leaving
// out the statuses nothing has.
func countPhrase(c Count) string {
	parts := []string{fmt.Sprintf("%d total", c.Total)}
	for _, p := range []struct {
		n     int
		label string
	}{
		{c.Passed, "passed"},
		{c.Failed, "failed"},
		{c.Skipped, "skipped"},
		{c.Untested, "untested"},
	} {
		if p.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", p.n, p.label))
		}
	}
	return strings.Join(parts, ", ")
}

// markdownCell keeps a value on one table row and out of the column syntax.
func markdownCell(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.ReplaceAll(s, "|", `\|`)
}

// codeSpans writes each of paths as Markdown code.
func codeSpans(paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = codeSpan(p)
	}
	return out
}

// codeSpan writes s as Markdown code: between runs of backticks longer
// than any in s, and apart from them by a space where s starts or ends
// with one, so that a backtick in s, as in a key of a response, does not
// end it.
func codeSpan(s string) string {
	longest, run := 0, 0
	for _, r := range s {
		if r == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	fence := strings.Repeat("`", longest+1)
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") {
		s = " " + s + " "
	}
	return fence + s + fence
}
