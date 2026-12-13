package tests

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"nibasuperapps/pkg/utils"
)

func TestFS10_ValidateDocumentFile_RejectsSpoofedHTML(t *testing.T) {
	html := []byte("<!DOCTYPE html><html><script>alert(1)</script></html>")
	_, _, err := utils.ValidateDocumentFile(bytes.NewReader(html), "evil.pdf", int64(len(html)), 10*1024*1024)
	assert.Error(t, err, "HTML spoofed as .pdf must be rejected")

	svg := []byte("<svg xmlns='http://www.w3.org/2000/svg'><script>alert(1)</script></svg>")
	_, _, err = utils.ValidateDocumentFile(bytes.NewReader(svg), "evil.png", int64(len(svg)), 10*1024*1024)
	assert.Error(t, err, "SVG/XML spoofed as .png must be rejected")

	realPDF := []byte("%PDF-1.7\n1 0 obj\n<< /Type /Catalog >>\nendobj\n")
	r, ct, err := utils.ValidateDocumentFile(bytes.NewReader(realPDF), "report.pdf", int64(len(realPDF)), 10*1024*1024)
	require.NoError(t, err)
	assert.Equal(t, "application/pdf", ct)
	assert.NotNil(t, r)

	// Disallowed extension
	_, _, err = utils.ValidateDocumentFile(strings.NewReader("echo hi"), "shell.sh", 7, 10*1024*1024)
	assert.Error(t, err)
}
