package catalog

// SetFirstYear lets a test start the read at a year it serves, instead of
// walking from 1900.
func SetFirstYear(s *Service, year int) { s.firstYear = year }

// SetMaxPeople lets a test keep fewer people than MaxPeople.
func SetMaxPeople(s *Service, n int) { s.maxPeople = n }
