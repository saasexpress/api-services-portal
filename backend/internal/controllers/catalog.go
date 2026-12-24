package controllers

// The v3 API exposes different summary and detail representations. Preserve
// their original field ordering for clients that serialize responses.
type catalogEnvironment struct {
	Name      any `json:"name"`
	Active    any `json:"active"`
	Flow      any `json:"flow"`
	Anonymous any `json:"anonymous,omitempty"`
	Hidden    any `json:"twoTieredHidden,omitempty"`
	Services  any `json:"services,omitempty"`
}
type catalogProduct struct {
	ID           any                  `json:"id,omitempty"`
	Name         any                  `json:"name"`
	Environments []catalogEnvironment `json:"environments"`
}
type catalogDetail struct {
	ID        any              `json:"id,omitempty"`
	Name      any              `json:"name"`
	Title     any              `json:"title,omitempty"`
	Notes     any              `json:"notes,omitempty"`
	License   any              `json:"license_title,omitempty"`
	Security  any              `json:"security_class,omitempty"`
	Audience  any              `json:"view_audience,omitempty"`
	Tags      any              `json:"tags,omitempty"`
	Published any              `json:"record_publish_date,omitempty"`
	InCatalog any              `json:"isInCatalog,omitempty"`
	Org       any              `json:"organization,omitempty"`
	Unit      any              `json:"organizationUnit,omitempty"`
	Products  []catalogProduct `json:"products"`
}
type catalogSummary struct {
	ID        any              `json:"id,omitempty"`
	Name      any              `json:"name"`
	Title     any              `json:"title,omitempty"`
	Notes     any              `json:"notes,omitempty"`
	License   any              `json:"license_title,omitempty"`
	Audience  any              `json:"view_audience,omitempty"`
	Security  any              `json:"security_class,omitempty"`
	Published any              `json:"record_publish_date,omitempty"`
	Tags      any              `json:"tags,omitempty"`
	Org       any              `json:"organization,omitempty"`
	Unit      any              `json:"organizationUnit,omitempty"`
	Products  []catalogProduct `json:"products"`
}

func catalogItem(d map[string]any, preview bool) catalogDetail {
	item := catalogDetail{d["id"], d["name"], d["title"], d["notes"], d["license_title"], d["security_class"], d["view_audience"], d["tags"], d["record_publish_date"], d["isInCatalog"], d["organization"], d["organizationUnit"], []catalogProduct{}}
	products, _ := d["products"].([]map[string]any)
	for _, p := range products {
		product := catalogProduct{p["id"], p["name"], []catalogEnvironment{}}
		envs, _ := p["environments"].([]any)
		for _, raw := range envs {
			e, _ := raw.(map[string]any)
			env := catalogEnvironment{e["name"], e["active"], e["flow"], e["anonymous"], e["twoTieredHidden"], nil}
			if preview {
				env.Services = e["services"]
			}
			product.Environments = append(product.Environments, env)
		}
		item.Products = append(item.Products, product)
	}
	return item
}
func catalogList(rows []map[string]any) []catalogSummary {
	out := []catalogSummary{}
	for _, row := range rows {
		d := catalogItem(row, false)
		out = append(out, catalogSummary{d.ID, d.Name, d.Title, d.Notes, d.License, d.Audience, d.Security, d.Published, d.Tags, d.Org, d.Unit, d.Products})
	}
	return out
}
