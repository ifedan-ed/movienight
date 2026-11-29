package images

// SetCatalogPage makes the catalog's pages small, so a test can stop a
// walk between pages without fetching hundreds of pictures.
func SetCatalogPage(n int) (restore func()) {
	old := catalogPage
	catalogPage = n
	return func() { catalogPage = old }
}
