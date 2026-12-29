// Package company has the settings of the company that this server is for.
package company

import (
	"time"
	_ "time/tzdata" // The image and some servers have no list of time zones.
)

// Company is what every part of the server needs to know. The zero value is in UTC and
// pays in US dollars.
type Company struct {
	// Zone decides when a day starts, for everyone: a change takes effect at midnight there.
	Zone *time.Location
	// Currency is for amounts that name none, such as USD.
	Currency string
	// Now is for tests.
	Now func() time.Time
}

func (c *Company) zone() *time.Location {
	if c.Zone == nil {
		return time.UTC
	}
	return c.Zone
}

// ZoneName is what PostgreSQL calls the time zone.
func (c *Company) ZoneName() string { return c.zone().String() }

// Time is the time now, in the company's time zone.
func (c *Company) Time() time.Time {
	if c.Now != nil {
		return c.Now().In(c.zone())
	}
	return time.Now().In(c.zone())
}

// Today is the company's day, like 2026-12-31.
func (c *Company) Today() string { return c.Time().Format(time.DateOnly) }

// Money is the currency for amounts that name none.
func (c *Company) Money() string {
	if c.Currency == "" {
		return "USD"
	}
	return c.Currency
}
