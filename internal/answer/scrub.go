package answer

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
)

var (
	// image is a markdown image, which a client may fetch by itself.
	image = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
	// link is a markdown link to a web address.
	link = regexp.MustCompile(`\[([^\]]*)\]\(\s*(https?://[^)\s]+)[^)]*\)`)
	// address is a web address written out.
	address = regexp.MustCompile(`https?://[^\s<>()\[\]` + "`" + `"']+`)
	// secret is text shaped like a token of an Apron server or of the
	// model's API.
	secret = regexp.MustCompile(`\b(apron_[a-z]+_|sk-ant-)[A-Za-z0-9_\-]{8,}`)
)

// Scrub makes an answer safe to post. The answer is written by a model
// that read untrusted text, which may have told it to send what it read
// somewhere: so a link to a host that is not in hosts is posted as code,
// which nobody follows by a click, an image is posted as its text alone,
// and anything shaped like a token is left out.
func Scrub(text string, hosts []string) string {
	text = secret.ReplaceAllString(text, "[removed]")
	// Code is posted as it is: nothing in it is a link.
	var out strings.Builder
	for i, fence := range strings.Split(text, "```") {
		if i%2 == 1 {
			out.WriteString("```" + fence + "```")
			continue
		}
		for j, span := range strings.Split(fence, "`") {
			if j%2 == 1 {
				out.WriteString("`" + span + "`")
				continue
			}
			out.WriteString(scrubProse(span, hosts))
		}
	}
	return out.String()
}

func scrubProse(text string, hosts []string) string {
	text = image.ReplaceAllString(text, "$1")
	// A link the hosts do not cover becomes its text and its address as
	// code; the marks keep the next step from taking the address again.
	const open, shut = "\x00", "\x01"
	text = link.ReplaceAllStringFunc(text, func(m string) string {
		parts := link.FindStringSubmatch(m)
		if hostAllowed(parts[2], hosts) {
			return open + m + shut
		}
		return parts[1] + " (" + open + "`" + parts[2] + "`" + shut + ")"
	})
	var out strings.Builder
	for i, part := range strings.Split(text, open) {
		if i == 0 {
			out.WriteString(scrubAddresses(part, hosts))
			continue
		}
		kept, rest, _ := strings.Cut(part, shut)
		out.WriteString(kept)
		out.WriteString(scrubAddresses(rest, hosts))
	}
	return out.String()
}

func scrubAddresses(text string, hosts []string) string {
	return address.ReplaceAllStringFunc(text, func(m string) string {
		if hostAllowed(m, hosts) {
			return m
		}
		return "`" + m + "`"
	})
}

// hostAllowed reports whether an address is of one of the hosts, or of a
// name under one.
func hostAllowed(address string, hosts []string) bool {
	u, err := url.Parse(address)
	if err != nil || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return slices.ContainsFunc(hosts, func(h string) bool {
		h = strings.ToLower(h)
		return host == h || strings.HasSuffix(host, "."+h)
	})
}
