package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestWorkStatusIsValid(t *testing.T) {
	assert.True(t, WorkStatusDraft.IsValid())
	assert.True(t, WorkStatusPublished.IsValid())
	assert.False(t, WorkStatus("archived").IsValid(), "los trabajos no se archivan: se despublican")
	assert.False(t, WorkStatus("").IsValid())
}

func TestWorkLocaleComplete(t *testing.T) {
	complete := WorkLocale{Title: "T", Summary: "S", Content: "C"}
	assert.True(t, complete.Complete(), "heading es opcional")

	for name, locale := range map[string]WorkLocale{
		"without title":   {Summary: "S", Content: "C"},
		"without summary": {Title: "T", Content: "C"},
		"without content": {Title: "T", Summary: "S"},
	} {
		assert.False(t, locale.Complete(), name)
	}
}

func TestWorkSlugEditable(t *testing.T) {
	work := &Work{Status: WorkStatusDraft}
	assert.True(t, work.SlugEditable())

	publishedAt := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	work.PublishedAt = &publishedAt
	assert.False(t, work.SlugEditable(), "un borrador que ya se publicó conserva su URL")
}
