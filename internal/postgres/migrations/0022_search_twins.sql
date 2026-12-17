-- finds an already recognized file of the same size, which may be a copy
CREATE INDEX search_twin ON search (size) WHERE vec IS NOT NULL;
