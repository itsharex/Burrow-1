package terminalpane

import (
	"net/url"
	"regexp"
	"strings"
)

var printedLink = regexp.MustCompile(`(?i)(https?://|mailto:)[^[:space:]<>"']+`)

func (t *Terminal) linkAt(ref *gridRef, col, row int) string {
	var small [256]byte
	var n uintptr
	rc := t.g.hyperlink(ref, &small[0], uintptr(len(small)), &n)
	var link string
	switch rc {
	case 0:
		link = string(small[:n])
	case -3:
		data := make([]byte, n)
		if n > 0 && t.g.hyperlink(ref, &data[0], n, &n) == 0 {
			link = string(data[:n])
		}
	}
	if link == "" {
		list := t.visible.rows
		idx := row - int(t.visible.scroll.Offset)
		for i, r := range list {
			if r.y == idx {
				start := i
				for start > 0 && list[start-1].wrapped {
					start--
				}
				var line strings.Builder
				offset := -1
				for j := start; j < len(list); j++ {
					x := 0
					for _, c := range list[j].cells {
						for x < c.column {
							line.WriteByte(' ')
							x++
						}
						if j == i && c.column == col {
							offset = line.Len()
						}
						line.WriteString(c.text)
						x = c.column + 1
					}
					if !list[j].wrapped {
						break
					}
				}
				text := line.String()
				for _, bounds := range printedLink.FindAllStringIndex(text, -1) {
					if offset >= bounds[0] && offset < bounds[1] {
						link = strings.TrimRight(text[bounds[0]:bounds[1]], ".,;:!?)]}")
						break
					}
				}
				break
			}
		}
	}
	parsed, err := url.Parse(link)
	if err != nil {
		return ""
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		if parsed.Host != "" {
			return link
		}
	case "mailto":
		return link
	}
	return ""
}
