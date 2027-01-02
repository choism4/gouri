package b

// Item is intentionally named identically to package a's Item to test disambiguation.
type Item struct {
	FromB int `json:"fromB"`
}
