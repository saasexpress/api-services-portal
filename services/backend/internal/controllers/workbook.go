package controllers

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"

	"github.com/saasexpress/api-services-portal/services/backend/internal/business"
)

//go:embed report.json
var reportFormat []byte

func (s Server) workbook(w http.ResponseWriter, r *http.Request) {
	var ids []string
	if raw := r.URL.Query().Get("ids"); raw != "" && json.Unmarshal([]byte(raw), &ids) != nil {
		validation(w, "ids", "Expected an array of resource IDs")
		return
	}
	report, err := s.Gateways.Report(r.Context(), subjectToken(r), ids)
	if err != nil {
		gatewayError(w, err)
		return
	}
	content, err := workbookBytes(report)
	if err != nil {
		failed(w)
		return
	}
	name := "bcgov_app_namespaces.xlsx"
	if strings.Contains(r.Pattern, "/gateways/") {
		name = "bcgov_app_gateways.xlsx"
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(content)
}

func workbookBytes(report business.Report) ([]byte, error) {
	var tabs []struct {
		ID, Label string
		Fields    []struct {
			Header, Key string
			Width       int
		}
	}
	if err := json.Unmarshal(reportFormat, &tabs); err != nil {
		return nil, err
	}
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	const rel = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	const sheet = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	const relationships = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`
	const mime = "application/vnd.openxmlformats-officedocument.spreadsheetml."
	var types, book, refs strings.Builder
	types.WriteString(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="` + mime + `sheet.main+xml"/>`)
	book.WriteString(`<workbook xmlns="` + sheet + `" xmlns:r="` + rel + `"><sheets>`)
	refs.WriteString(relationships)
	for idx, tab := range tabs {
		n := idx + 1
		path := fmt.Sprintf("worksheets/sheet%d.xml", n)
		fmt.Fprintf(&book, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, tab.Label, n, n)
		fmt.Fprintf(&refs, `<Relationship Id="rId%d" Type="%s/worksheet" Target="%s"/>`, n, rel, path)
		fmt.Fprintf(&types, `<Override PartName="/xl/%s" ContentType="%sworksheet+xml"/>`, path, mime)
		w, err := z.Create("xl/" + path)
		if err != nil {
			return nil, err
		}
		fmt.Fprint(w, `<worksheet xmlns="`+sheet+`"><cols>`)
		for i, col := range tab.Fields {
			fmt.Fprintf(w, `<col min="%d" max="%d" width="%d" customWidth="1"/>`, i+1, i+1, col.Width)
		}
		fmt.Fprint(w, `</cols><sheetData>`)
		rows := report[tab.ID]
		for i := -1; i < len(rows); i++ {
			fmt.Fprint(w, "<row>")
			for _, col := range tab.Fields {
				text := col.Header
				if i >= 0 {
					v := rows[i][col.Key]
					if number, ok := v.(float64); ok {
						fmt.Fprintf(w, "<c><v>%g</v></c>", number)
						continue
					}
					text = ""
					if v != nil {
						text = fmt.Sprint(v)
					}
				}
				// User-controlled strings are never interpreted as formulas.
				fmt.Fprint(w, `<c t="inlineStr"><is><t xml:space="preserve">`)
				if err := xml.EscapeText(w, []byte(text)); err != nil {
					return nil, err
				}
				fmt.Fprint(w, "</t></is></c>")
			}
			fmt.Fprint(w, "</row>")
		}
		fmt.Fprint(w, "</sheetData></worksheet>")
	}
	files := map[string]string{
		"[Content_Types].xml":        types.String() + "</Types>",
		"_rels/.rels":                relationships + `<Relationship Id="rId1" Type="` + rel + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/workbook.xml":            book.String() + "</sheets></workbook>",
		"xl/_rels/workbook.xml.rels": refs.String() + "</Relationships>",
	}
	for path, data := range files {
		w, err := z.Create(path)
		if err != nil {
			return nil, err
		}
		if _, err = w.Write([]byte(data)); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return archive.Bytes(), nil
}
