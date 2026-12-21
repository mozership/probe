package report

import (
	"fmt"
	"html"
	"io"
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
	var b strings.Builder
	var cuts []int

	fmt.Fprintf(&b, "# %s\n\n", r.Name)
	if r.Description != "" {
		fmt.Fprintf(&b, "%s\n\n", strings.TrimSpace(r.Description))
	}

	fmt.Fprintf(&b, "**%s** in %.2fs. Jobs: %s. Steps: %s.\n\n",
		markdownStatus(r.Status), msToSec(r.DurationMs),
		countPhrase(r.Summary.Jobs), countPhrase(r.Summary.Steps))
	if p := r.Partial(); p != "" {
		fmt.Fprintf(&b, "%s.\n\n", markdownCell(p))
	}

	cuts = append(cuts, b.Len())
	b.WriteString("| Job | Status | Steps | Duration |\n")
	b.WriteString("|---|---|---|---|\n")
	for _, job := range r.Jobs {
		var passed int
		for _, st := range job.Steps {
			if st.Status == Passed {
				passed++
			}
		}
		fmt.Fprintf(&b, "| %s | %s | %d/%d | %.2fs |\n",
			markdownCell(job.Name), job.Status, passed, len(job.Steps), msToSec(job.DurationMs))
	}

	latencies := false
	for _, job := range r.Jobs {
		for _, st := range job.Steps {
			if st.Repeat == nil || st.Repeat.Latency == nil {
				continue
			}
			if !latencies {
				cuts = append(cuts, b.Len())
				b.WriteString("\n## Response Times\n\n")
				b.WriteString("| Job | Step | Runs | Min | p50 | p90 | p95 | p99 | Max |\n")
				b.WriteString("|---|---|---|---|---|---|---|---|---|\n")
				latencies = true
			}
			l := st.Repeat.Latency
			fmt.Fprintf(&b, "| %s | %d. %s | %d | %s | %s | %s | %s | %s | %s |\n",
				markdownCell(job.Name), st.Index, markdownCell(st.Name), l.Count,
				FormatMs(l.MinMs), FormatMs(l.P50Ms), FormatMs(l.P90Ms),
				FormatMs(l.P95Ms), FormatMs(l.P99Ms), FormatMs(l.MaxMs))
		}
	}

	if r.Baseline != nil {
		compared := false
		for _, job := range r.Jobs {
			for _, st := range job.Steps {
				if st.Repeat == nil || st.Repeat.Latency == nil {
					continue
				}
				if !compared {
					cuts = append(cuts, b.Len())
					b.WriteString("\n## Compared to the Baseline\n\n")
					fmt.Fprintf(&b, "%s, before → now.\n\n", baselinePhrase(r.Baseline))
					b.WriteString("| Job | Step | Runs | p50 | p95 | p99 | Success |\n")
					b.WriteString("|---|---|---|---|---|---|---|\n")
					compared = true
				}
				fmt.Fprintf(&b, "| %s | %d. %s | %s |\n",
					markdownCell(job.Name), st.Index, markdownCell(st.Name),
					strings.Join(comparison(st.Repeat), " | "))
			}
		}
	}

	mutated := false
	for _, job := range r.Jobs {
		for _, st := range job.Steps {
			mu := st.Mutation
			if mu == nil {
				continue
			}
			if !mutated {
				cuts = append(cuts, b.Len())
				b.WriteString("\n## What the Tests Let Through\n\n")
				b.WriteString("Each response a test held for was changed one place at a time, and the test evaluated again.\n\n")
				b.WriteString("| Job | Step | Let through | Changes let through | Not read |\n")
				b.WriteString("|---|---|---|---|---|\n")
				mutated = true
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
			fmt.Fprintf(&b, "| %s | %d. %s | %s | %s | %s |\n",
				markdownCell(job.Name), st.Index, markdownCell(st.Name),
				count, markdownCell(strings.Join(changes, ", ")),
				markdownCell(strings.Join(codeSpans(mu.Unread), ", ")))
		}
	}

	// The responses compared with the baseline's: those that differ, in a
	// table, and how many are as the baseline's.
	compared, same := 0, 0
	for _, job := range r.Jobs {
		for _, st := range job.Steps {
			c := st.Baseline
			if c == nil {
				continue
			}
			if compared == 0 {
				cuts = append(cuts, b.Len())
				b.WriteString("\n## What Changed Since the Baseline\n\n")
			}
			compared++
			if len(c.Differences) == 0 {
				same++
				continue
			}
			if compared-same == 1 {
				b.WriteString("| Job | Step | Differences |\n")
				b.WriteString("|---|---|---|\n")
			}
			var diffs []string
			for _, d := range c.Differences {
				// The change holds values of the response, which are shown
				// as they are, masks too, rather than read as Markdown.
				diffs = append(diffs, codeSpan(d.Path)+" "+codeSpan(d.Change))
			}
			fmt.Fprintf(&b, "| %s | %d. %s | %s |\n",
				markdownCell(job.Name), st.Index, markdownCell(st.Name),
				markdownCell(strings.Join(diffs, ", ")))
		}
	}
	if compared > 0 {
		if compared > same {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "%d of %d responses compared are as the baseline's.\n", same, compared)
	}

	failures := false
	failure := func() {
		if !failures {
			cuts = append(cuts, b.Len())
			b.WriteString("\n## Failures\n\n")
			failures = true
		}
		cuts = append(cuts, b.Len())
	}
	for _, job := range r.Jobs {
		for _, st := range job.Steps {
			if st.Status != Failed {
				continue
			}
			failure()
			writeMarkdownFailure(&b, job, st, payloads)
		}
		if rt := job.RepeatTest; rt != nil && rt.Status == Failed {
			failure()
			writeMarkdownRepeatTestFailure(&b, job, "repeat test", rt)
		}
		if rt := job.BaselineTest; rt != nil && rt.Status == Failed {
			failure()
			writeMarkdownRepeatTestFailure(&b, job, "baseline test", rt)
		}
	}

	// Every block ends in a blank line; the page itself ends in one newline.
	return strings.TrimRight(b.String(), "\n") + "\n", cuts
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
