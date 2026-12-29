/*
Copyright 2026 The pdfcpu Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

	http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package test

import (
	"bytes"
	"fmt"
	"regexp"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
)

const infoTestPageContent = "0 0 100 100 re f"

func pdfWithInfoAndXMPMetadata() []byte {
	const xmp = `<x:xmpmeta xmlns:x="adobe:ns:meta/">` +
		`<rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#">` +
		`<rdf:Description xmlns:xmp="http://ns.adobe.com/xap/1.0/">` +
		`<xmp:ModifyDate>2021-01-01T00:00:00Z</xmp:ModifyDate>` +
		`</rdf:Description></rdf:RDF></x:xmpmeta>`

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.5\n%\xFF\xFF\xFF\xFF\n")
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R /Metadata 4 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << >> /Contents 6 0 R >>",
		fmt.Sprintf("<< /Type /Metadata /Subtype /XML /Length %d >>\nstream\n%s\nendstream", len(xmp), xmp),
		"<< /ModDate (D:20200101000000Z) >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(infoTestPageContent), infoTestPageContent),
	}
	offsets := make([]int, 0, len(objects))
	for i, body := range objects {
		offsets = append(offsets, appendObject(&buf, i+1, body))
	}
	xrefOffset := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R /Info 5 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xrefOffset)
	return buf.Bytes()
}

func encryptedPDFWithUnreadableModDate(t *testing.T, password string) []byte {
	t.Helper()

	conf := model.NewRC4Configuration(password, password, 128)
	conf.WriteObjectStream = false
	conf.WriteXRefStream = false
	var encrypted bytes.Buffer
	if err := api.Encrypt(t.Context(), bytes.NewReader(pdfWithInfoAndXMPMetadata()), &encrypted, conf); err != nil {
		t.Fatalf("encrypt: %v", err)
	}

	modDateEntry := regexp.MustCompile(`(?s)/ModDate\s*\((?:[^\\)]|\\.)*\)`)
	if got := len(modDateEntry.FindAll(encrypted.Bytes(), -1)); got != 1 {
		t.Fatalf("ModDate entries = %d, want 1", got)
	}
	return modDateEntry.ReplaceAllFunc(encrypted.Bytes(), func(entry []byte) []byte {
		unreadable := bytes.Repeat([]byte("x"), len(entry))
		valueStart := bytes.IndexByte(entry, '(') + 1
		copy(unreadable, entry[:valueStart])
		unreadable[len(unreadable)-1] = ')'
		return unreadable
	})
}

func TestDecryptPDFWithUnreadableInfoModDate(t *testing.T) {
	const password = "upw"

	conf := model.NewDefaultConfiguration()
	conf.UserPW = password
	conf.OwnerPW = password
	var decrypted bytes.Buffer
	if err := api.Decrypt(t.Context(), bytes.NewReader(encryptedPDFWithUnreadableModDate(t, password)), &decrypted, conf); err != nil {
		t.Fatalf("decrypt: %v", err)
	}

	ctx, err := api.ReadContext(t.Context(), bytes.NewReader(decrypted.Bytes()), model.NewDefaultConfiguration())
	if err != nil {
		t.Fatalf("read decrypted output: %v", err)
	}
	if ctx.Encrypt != nil {
		t.Fatal("decrypted output is still encrypted")
	}
	if err := api.ValidateContext(t.Context(), ctx); err != nil {
		t.Fatalf("validate decrypted output: %v", err)
	}
	pageDict, _, _, err := ctx.PageDict(t.Context(), 1, false)
	if err != nil {
		t.Fatalf("read page: %v", err)
	}
	pageContent, err := ctx.PageContent(pageDict, 1)
	if err != nil {
		t.Fatalf("read page content: %v", err)
	}
	if !bytes.Contains(pageContent, []byte(infoTestPageContent)) {
		t.Fatalf("page content = %q, want %q", pageContent, infoTestPageContent)
	}
}
