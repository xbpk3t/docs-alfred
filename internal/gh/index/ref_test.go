package ghindex

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseCatalogRefSpecialHosts(t *testing.T) {
	tests := []struct {
		url  string
		want string
	}{
		{"https://gitlab.com/kalilinux/packages/truecrack", "kalilinux/packages/truecrack"},
		{"https://codeberg.org/wvhulle/bootvine", "wvhulle/bootvine"},
		{"https://gitea.com/gitea/gitea-mcp", "gitea/gitea-mcp"},
		{"https://git.sr.ht/~khumba/nvd", "~khumba/nvd"},
		{"https://git.sr.ht/~khumba/nvd/tree/main", "~khumba/nvd"},
		{"https://repo.or.cz/socat.git", "repo.or.cz/socat"},
		{"https://savannah.gnu.org/projects/bash/", "savannah.gnu.org/bash"},
		{"https://git.savannah.gnu.org/cgit/bash.git", "git.savannah.gnu.org/bash"},
		{"https://sourceforge.net/projects/pdfcrack/", "sourceforge.net/pdfcrack"},
		{"https://sourceforge.net/p/pdfcrack/files", "sourceforge.net/pdfcrack"},
		{"https://www.gnu.org/software/ddrescue/", "www.gnu.org/ddrescue"},
		{"https://exiftool.org/", "exiftool.org"},
	}

	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			ref, ok := ParseCatalogRef(tt.url)
			require.True(t, ok)
			assert.Equal(t, tt.want, ref.Title)
		})
	}
}

func TestParseCatalogRefRejectsNonHTTP(t *testing.T) {
	_, ok := ParseCatalogRef("ftp://example.com/owner/repo")
	assert.False(t, ok)

	_, ok = ParseCatalogRef("not-a-url")
	assert.False(t, ok)
}
