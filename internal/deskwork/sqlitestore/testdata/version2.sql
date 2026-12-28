-- A worklist file as musher 0.8.9 wrote it, dumped as SQL. Never write it again.
CREATE TABLE items (
		desk               TEXT NOT NULL REFERENCES worklists (desk),
		ref                TEXT NOT NULL,
		id                 TEXT NOT NULL UNIQUE,
		phase              TEXT NOT NULL,
		position           TEXT,
		closed_order       INTEGER,
		source_system      TEXT,
		source_external_id TEXT,
		document           TEXT NOT NULL,
		PRIMARY KEY (desk, ref)
	) STRICT;
INSERT INTO "items" VALUES('support','w-7k3f','01a2beb6-03a1-7c92-8f14-d93a160b83b2','READY','a0',NULL,'github','acme/shop#1','{"id":"01a2beb6-03a1-7c92-8f14-d93a160b83b2","ref":"w-7k3f","title":"One","summary":"Why","phase":"READY","source":{"system":"github","externalId":"acme/shop#1","title":"Theirs","readAt":"2026-12-28T22:12:09.249Z"},"checks":[{"id":"c-1","sentence":"It works.","state":"OPEN"}],"blocks":[{"id":"b-1","reason":"DEPENDENCY","note":"Two first","item":"w-9m2q","since":"2026-12-28T22:12:09.25Z"}],"addedBy":{"name":"d2","role":"COORDINATOR"},"addedAt":"2026-12-28T22:12:09.249Z","updatedAt":"2026-12-28T22:12:09.25Z","shapedAt":"2026-12-28T22:12:09.25Z","generation":3}');
INSERT INTO "items" VALUES('support','w-9m2q','01a2beb6-03a2-74eb-ad89-1912993e1ff8','BACKLOG','Zz',NULL,NULL,NULL,'{"id":"01a2beb6-03a2-74eb-ad89-1912993e1ff8","ref":"w-9m2q","title":"Two","phase":"BACKLOG","addedBy":{"name":"d2","role":"COORDINATOR"},"addedAt":"2026-12-28T22:12:09.25Z","updatedAt":"2026-12-28T22:12:09.25Z","generation":1}');
INSERT INTO "items" VALUES('support','w-2b6c','01a2beb6-03a3-70ca-8d50-88525c2d8d64','CLOSED',NULL,1,NULL,NULL,'{"id":"01a2beb6-03a3-70ca-8d50-88525c2d8d64","ref":"w-2b6c","title":"Three","phase":"CLOSED","outcome":"COMPLETED","result":"Done before.","notes":"An early note","holder":{"name":"d2"},"addedBy":{"name":"d2","role":"COORDINATOR"},"addedAt":"2026-12-28T22:12:09.251Z","updatedAt":"2026-12-28T22:12:09.251Z","startedAt":"2026-12-28T22:12:09.251Z","closedAt":"2026-12-28T22:12:09.251Z","generation":3}');
CREATE TABLE operations (
		seq        INTEGER PRIMARY KEY AUTOINCREMENT,
		id         TEXT NOT NULL UNIQUE,
		desk       TEXT NOT NULL REFERENCES worklists (desk),
		ref        TEXT,
		action     TEXT NOT NULL,
		arguments  TEXT NOT NULL,
		actor_name TEXT NOT NULL,
		actor_role TEXT NOT NULL,
		at         INTEGER NOT NULL,
		generation INTEGER
	) STRICT;
INSERT INTO "operations" VALUES(1,'01a2beb6-03a2-71b7-90b6-c79b0ddaad8d','support','w-7k3f','add','{"id":"01a2beb6-03a1-7c92-8f14-d93a160b83b2","ref":"w-7k3f","title":"One","summary":"Why","source":{"system":"github","externalId":"acme/shop#1","title":"Theirs","readAt":"2026-12-28T22:12:09.249Z"},"checks":[{"id":"c-1","sentence":"It works."}]}','d2','COORDINATOR',1798495929249,1);
INSERT INTO "operations" VALUES(2,'01a2beb6-03a2-7634-af02-c8d954fbdc7b','support','w-9m2q','add','{"id":"01a2beb6-03a2-74eb-ad89-1912993e1ff8","ref":"w-9m2q","title":"Two"}','d2','COORDINATOR',1798495929250,1);
INSERT INTO "operations" VALUES(3,'01a2beb6-03a2-799c-834d-9d501cad96df','support','w-7k3f','shape','{"ref":"w-7k3f"}','d2','COORDINATOR',1798495929250,2);
INSERT INTO "operations" VALUES(4,'01a2beb6-03a2-7d54-ba15-64cb6b374fd9','support','w-7k3f','block','{"ref":"w-7k3f","blockId":"b-1","reason":"DEPENDENCY","note":"Two first","item":"w-9m2q"}','d2','COORDINATOR',1798495929250,3);
INSERT INTO "operations" VALUES(5,'01a2beb6-03a3-7207-8513-3f905404fcd9','support','w-2b6c','add','{"id":"01a2beb6-03a3-70ca-8d50-88525c2d8d64","ref":"w-2b6c","title":"Three","notes":"An early note"}','d2','COORDINATOR',1798495929251,1);
INSERT INTO "operations" VALUES(6,'01a2beb6-03a3-7490-a109-972cbab44cea','support','w-2b6c','take','{"ref":"w-2b6c"}','d2','COORDINATOR',1798495929251,2);
INSERT INTO "operations" VALUES(7,'01a2beb6-03a3-7707-8303-0e6ef8f3fca9','support','w-2b6c','close','{"ref":"w-2b6c","outcome":"COMPLETED","result":"Done before."}','d2','COORDINATOR',1798495929251,3);
INSERT INTO "operations" VALUES(8,'01a2beb6-03a3-7a20-9087-eb7ade160a8a','support','w-9m2q','move','{"ref":"w-9m2q","to":"top"}','d2','COORDINATOR',1798495929251,1);
INSERT INTO "operations" VALUES(9,'01a2beb6-03a3-7c89-918c-ef995175fbde','support',NULL,'set-limit','{"limit":3}','d2','COORDINATOR',1798495929251,NULL);
CREATE TABLE worklists (
		desk           TEXT PRIMARY KEY,
		progress_limit INTEGER
	) STRICT;
INSERT INTO "worklists" VALUES('support',3);
CREATE UNIQUE INDEX items_position ON items (desk, position) WHERE position IS NOT NULL;
CREATE INDEX items_closed ON items (desk, closed_order) WHERE closed_order IS NOT NULL;
CREATE UNIQUE INDEX items_source ON items (desk, source_system, source_external_id) WHERE source_system IS NOT NULL;
CREATE INDEX operations_item ON operations (desk, ref, seq);
CREATE TRIGGER items_are_kept BEFORE DELETE ON items
		BEGIN SELECT RAISE(ABORT, 'work items are never deleted'); END;
CREATE TRIGGER operations_are_kept BEFORE DELETE ON operations
		BEGIN SELECT RAISE(ABORT, 'the operation log is only added to'); END;
CREATE TRIGGER operations_are_final BEFORE UPDATE ON operations
		BEGIN SELECT RAISE(ABORT, 'the operation log is only added to'); END;
DELETE FROM "sqlite_sequence";
INSERT INTO "sqlite_sequence" VALUES('operations',9);
PRAGMA user_version = 2;
