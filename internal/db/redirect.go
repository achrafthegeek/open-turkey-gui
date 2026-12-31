package db

import "fmt"

// RedirectConfig returns the redirect URLs, in the order they were added, and
// whether one is picked at random.
func (d *DB) RedirectConfig() (urls []string, random bool, err error) {
	if err := d.conn.QueryRow("SELECT random FROM redirect_settings WHERE id = 1").Scan(&random); err != nil {
		return nil, false, fmt.Errorf("failed to read redirect settings: %w", err)
	}
	rows, err := d.conn.Query("SELECT url FROM redirect_urls ORDER BY id")
	if err != nil {
		return nil, false, fmt.Errorf("failed to fetch redirect URLs: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			return nil, false, fmt.Errorf("failed to read redirect URL: %w", err)
		}
		urls = append(urls, u)
	}
	return urls, random, rows.Err()
}

// AddRedirectURLs adds URLs to the redirect list. Ones already there are ignored.
func (d *DB) AddRedirectURLs(urls []string) error {
	return d.eachRedirectURL("INSERT OR IGNORE INTO redirect_urls (url) VALUES (?)", urls)
}

// RemoveRedirectURLs removes URLs from the redirect list. Ones that aren't
// there are ignored.
func (d *DB) RemoveRedirectURLs(urls []string) error {
	return d.eachRedirectURL("DELETE FROM redirect_urls WHERE url = ?", urls)
}

func (d *DB) eachRedirectURL(query string, urls []string) error {
	tx, err := d.conn.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer tx.Rollback()
	for _, u := range urls {
		if _, err := tx.Exec(query, u); err != nil {
			return fmt.Errorf("failed to save redirect URL '%s': %w", u, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to save redirect URLs: %w", err)
	}
	return nil
}

// SetRedirectRandom switches random order on or off.
func (d *DB) SetRedirectRandom(random bool) error {
	if _, err := d.conn.Exec("UPDATE redirect_settings SET random = ? WHERE id = 1", random); err != nil {
		return fmt.Errorf("failed to save redirect settings: %w", err)
	}
	return nil
}
