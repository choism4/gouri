package a

// Item is intentionally named identically to package b's Item to test disambiguation.
type Item struct {
	FromA string `json:"fromA"`
}
