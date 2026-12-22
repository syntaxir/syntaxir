package optcatalog

import (
	"errors"
	"fmt"
	"strings"
)

// CheckPageProse reports a mechanism page whose hand-written part is incomplete: a summary or a
// section of PageSections that is missing or empty, a section out of order, or a section that
// PageSections does not name.
func CheckPageProse(name string, data []byte) error {
	s := string(data)
	end := "<!-- /generated:" + FactsRegion + " -->"
	i := strings.Index(s, end)
	if i < 0 {
		return fmt.Errorf("%s has no generated %s region", name, FactsRegion)
	}
	s = s[i+len(end):]
	parts := strings.Split("\n"+s, "\n## ")
	if prose(parts[0]) == "" {
		return fmt.Errorf("%s has no summary after its facts", name)
	}
	var errs []error
	if len(parts)-1 != len(PageSections) {
		errs = append(errs, fmt.Errorf("%s has %d sections, want %d: %s", name, len(parts)-1, len(PageSections), strings.Join(PageSections, ", ")))
	}
	for k, part := range parts[1:] {
		heading, body, _ := strings.Cut(part, "\n")
		if k < len(PageSections) && heading != PageSections[k] {
			errs = append(errs, fmt.Errorf("%s: section %d is %q, want %q", name, k+1, heading, PageSections[k]))
		}
		if prose(body) == "" {
			errs = append(errs, fmt.Errorf("%s: the section %q is empty", name, heading))
		}
	}
	return errors.Join(errs...)
}
