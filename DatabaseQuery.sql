
-- For REST API without Pagination
-- create table users (
-- 	id serial primary key,
-- 	email varchar(50) unique not null,
-- 	first_name varchar(50) not null,
-- 	last_name varchar(50) not null,
-- 	password varchar(100) not null,
-- 	user_active bool not null,
-- 	created_at TIMESTAMP default current_timestamp,
-- 	updated_at TIMESTAMP default current_timestamp
-- );



-- For REST API with Pagination, Here we're using id(uuid) and created_at(timestamp)
-- field as index.
-- for the faster queries, I make an index with multiple tables, which is the PK and the created timestamp; 
-- as you can see from the above schema, I made an index named "idx_users_pagination"
-- 
-- I’ll use the UUID, which is my primary key and combine it with create timestamp
-- Combine those two into a string, then I encode it to a base64 string
-- And return that encoded string as a cursor for the next page, so the user can use it to fetch the next page of their request.

BEGIN;
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

DROP TABLE IF EXISTS "refresh_tokens";
DROP TABLE IF EXISTS "users";

CREATE TABLE "users" (
    id VARCHAR(255) PRIMARY KEY NOT NULL DEFAULT (uuid_generate_v4()),
    email VARCHAR(50) UNIQUE NOT NULL,
    first_name VARCHAR(50) NOT NULL,
    last_name VARCHAR(50) NOT NULL,
    password VARCHAR(100) NOT NULL,
    role VARCHAR(20) NOT NULL DEFAULT 'user' CHECK (role IN ('admin', 'viewer', 'user')),
    user_active BOOLEAN NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_users_pagination ON users (created_at DESC, id DESC);

CREATE TABLE "refresh_tokens" (
    id VARCHAR(255) PRIMARY KEY NOT NULL DEFAULT (uuid_generate_v4()),
    user_id VARCHAR(255) NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    family_id VARCHAR(255) NOT NULL,
    token_hash VARCHAR(64) UNIQUE NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_refresh_tokens_user_id ON refresh_tokens(user_id);
CREATE INDEX idx_refresh_tokens_family_id ON refresh_tokens(family_id);

COMMIT;

-- Seed users across roles (bcrypt hash corresponds to password: "secret")
-- Seed users with bcrypt hash for "secret"
INSERT INTO users (email, first_name, last_name, role, user_active, password)
VALUES
('admin@example.com', 'admin', 'admin', 'admin', TRUE, '$2a$10$1jq8z/EIB1SZ6nfbQHxvYucndlJOiZqp7Ov/hvVBp4PtSl800EPEq'),
('admin2@example.com', 'admin2', 'admin2', 'viewer', TRUE, '$2a$10$1jq8z/EIB1SZ6nfbQHxvYucndlJOiZqp7Ov/hvVBp4PtSl800EPEq'),
('testUser1@example.com', 'testUser1', 'testUser1', 'user', TRUE, '$2a$10$1jq8z/EIB1SZ6nfbQHxvYucndlJOiZqp7Ov/hvVBp4PtSl800EPEq');



-- drop table users;
-- ROLLBACK;

-- insert into users(email, first_name, last_name, user_active, password)
-- values('admin@example.com', 'admin', 'admin', 'true', 'secret')
-- RETURNING id;

-- insert into users(email, first_name, last_name, user_active, password)
-- values
-- ('admin2@example.com', 'admin2', 'admin2', 'true', 'secret'),
-- ('testUser1@example.com', 'testUser1', 'testUser1', 'true', 'secrettestuser1');

-- select * from users;

-- select id, email, first_name, last_name, password, user_active, created_at, updated_at from users where email = 'testUser1@example.com';

-- Note:
--  Drop Order Matters: Because refresh_tokens.user_id has REFERENCES users(id), running DROP TABLE IF EXISTS "users"; without dropping refresh_tokens first will fail with a dependency error unless you use CASCADE. Dropping refresh_tokens first keeps the reset clean.
-- Bcrypt Seed Passwords: Right after COMMIT;, update one of your seed users with a real bcrypt hash so you can immediately test POST /api/v1/auth/login
-- Password hash below corresponds to "secret"
-- UPDATE users$
-- SET password = '$2a$12$uIPy9UwEajgu.ogOhic.AePPA/R3bSyPVylUkG07ICEhwgo.Z4Le2'
-- WHERE email = 'admin@example.com';
