package sources

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
)

// maxHeadings bounds the headings the outline shows of one file.
const maxHeadings = 150

// heading matches a markdown heading of level 1 to 3.
var heading = regexp.MustCompile(`^#{1,3} \S`)

// Outline describes the folders for the prompt: the files at the top of
// each, the markdown ones with their headings and the lines they are on,
// and below the top only how many files each directory holds, which the
// model lists or searches when it needs them.
func (s *Set) Outline(ctx context.Context) string {
	var out strings.Builder
	for _, f := range s.folders {
		var top []string
		deeper := map[string]int{}
		_, _ = f.walk(ctx, ".", false, func(rel string) error {
			if dir := path.Dir(rel); dir != "." {
				deeper[dir]++
			} else {
				top = append(top, rel)
			}
			return nil
		})
		fmt.Fprintf(&out, "## Folder %s\n\n", f.Name)
		for _, rel := range top {
			content, err := f.read(rel)
			if err != nil {
				continue
			}
			lines := strings.Split(string(content), "\n")
			fmt.Fprintf(&out, "%s/%s (%d lines)\n", f.Name, rel, len(lines))
			if !strings.HasSuffix(rel, ".md") {
				continue
			}
			fenced, shown := false, 0
			for n, line := range lines {
				if strings.HasPrefix(line, "```") {
					fenced = !fenced
				}
				if fenced || !heading.MatchString(line) {
					continue
				}
				if shown++; shown > maxHeadings {
					out.WriteString("  [more headings: search the file for ^#]\n")
					break
				}
				fmt.Fprintf(&out, "  %d %s\n", n+1, strings.TrimSpace(line))
			}
		}
		dirs := make([]string, 0, len(deeper))
		for dir := range deeper {
			dirs = append(dirs, dir)
		}
		sort.Strings(dirs)
		for _, dir := range dirs {
			fmt.Fprintf(&out, "%s/%s/ (%d files)\n", f.Name, dir, deeper[dir])
		}
		out.WriteString("\n")
	}
	return out.String()
}

// Pinned returns the pinned files whole, each line with its number, for
// the prompt.
func (s *Set) Pinned() string {
	var out strings.Builder
	for _, f := range s.folders {
		for _, pin := range f.Pin {
			content, err := f.read(pin)
			if err != nil {
				continue
			}
			fmt.Fprintf(&out, "<file path=%q>\n", path.Join(f.Name, pin))
			for n, line := range strings.Split(strings.TrimSuffix(string(content), "\n"), "\n") {
				fmt.Fprintf(&out, "%d\t%s\n", n+1, line)
			}
			out.WriteString("</file>\n\n")
		}
	}
	return out.String()
}

// Stamp changes when a file the bot may read is added, removed or
// written, so that an outline made earlier can be made again.
func (s *Set) Stamp(ctx context.Context) string {
	count, newest, size := 0, int64(0), int64(0)
	for _, f := range s.folders {
		_, _ = f.walk(ctx, ".", false, func(rel string) error {
			if info, err := f.root.Lstat(rel); err == nil {
				count++
				size += info.Size()
				newest = max(newest, info.ModTime().UnixNano())
			}
			return nil
		})
	}
	return fmt.Sprintf("%d-%d-%d", count, size, newest)
}
