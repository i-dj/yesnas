-- Records the usage of each storage once a day, used to work out growth
CREATE TABLE space (
    day  date PRIMARY KEY,
    data jsonb NOT NULL
);
