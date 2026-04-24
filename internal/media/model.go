package media

import "database/sql"

type Media struct {
	Path       string
	Name       string
	Extension  string
	Size       int64
	MimeType   sql.NullString
	CreatedAt  sql.NullString
	Make       sql.NullString
	Model      sql.NullString
	MD5        sql.NullString
	LastSeen   sql.NullString
}
