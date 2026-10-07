package yacreader

// schemaSQL is a trimmed-down subset of library.ydb's real schema,
// limited to the tables/columns this package queries. Verified against
// the actual CREATE TABLE statements in a real library.ydb during
// planning; the real file has many additional columns we simply never
// select.
const schemaSQL = `
CREATE TABLE comic_info (
	id INTEGER PRIMARY KEY,
	title TEXT,
	series TEXT,
	number TEXT,
	numPages INTEGER,
	hash TEXT UNIQUE NOT NULL,
	currentPage INTEGER DEFAULT 1,
	read BOOLEAN DEFAULT 0,
	hasBeenOpened BOOLEAN DEFAULT 0,
	lastTimeOpened INTEGER DEFAULT 0,
	added INTEGER
);
CREATE TABLE folder (
	id INTEGER PRIMARY KEY,
	parentId INTEGER NOT NULL,
	name TEXT NOT NULL,
	path TEXT NOT NULL,
	firstChildHash TEXT,
	added INTEGER,
	FOREIGN KEY(parentId) REFERENCES folder(id)
);
CREATE TABLE comic (
	id INTEGER PRIMARY KEY,
	parentId INTEGER NOT NULL,
	comicInfoId INTEGER NOT NULL,
	fileName TEXT NOT NULL,
	path TEXT,
	FOREIGN KEY(parentId) REFERENCES folder(id),
	FOREIGN KEY(comicInfoId) REFERENCES comic_info(id)
);
`
