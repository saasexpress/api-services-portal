package controllers

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"testing"

	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
)

func TestWorkbook(t *testing.T) {
	b, err := workbookBytes(business.Report{"namespaces": {{"name": "=A1&B2<hello>"}}})
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil || len(z.File) != 13 {
		t.Fatal("workbook", err)
	}
	for _, file := range z.File {
		f, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		if file.Name == "xl/worksheets/sheet1.xml" && !bytes.Contains(raw, []byte("=A1&amp;B2&lt;hello&gt;")) {
			t.Fatal("missing escaped cell")
		}
		if err = xml.Unmarshal(raw, new(any)); err != nil {
			t.Fatal(file.Name, err)
		}
	}
}
