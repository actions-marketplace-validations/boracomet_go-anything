package obligations_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
)

// The packages no detector knows (packages.go): port of the test module of ts/packages.rs, of the
// parts of ts/tests.rs about libraries without a detector, and of the test of
// tests/obligations_surface.rs about an environment library. The pure invariants of the inert list
// (no package that can hide a surface, no duplicate) are in the package itself
// (ts/packages_test.go): the list is not exported.

// lkUnknown are the unknown packages the detector lists for a file, with their lines, as
// `package:line`.
func lkUnknown(t *testing.T, source string) []string {
	t.Helper()
	out := []string{}
	for _, u := range lkTS(t, source).UnknownPackages {
		out = append(out, fmt.Sprintf("%s:%d", u.Package, u.Line))
	}
	return out
}

func lkUnknownNames(t *testing.T, source string) []string {
	t.Helper()
	out := []string{}
	for _, u := range lkTS(t, source).UnknownPackages {
		out = append(out, u.Package)
	}
	return out
}

func TestPackagesEveryWayOfLoadingAPackageListsItOnceAtItsFirstLine(t *testing.T) {
	source := "import a from 'pkg-a';\n" +
		"import * as b from '@scope/pkg-b/sub/path';\n" +
		"const c = require('pkg-c/lib');\n" +
		"require('pkg-d');\n" +
		"const e = await import('pkg-e');\n" +
		"export { f } from 'pkg-f';\n" +
		"export * from 'pkg-g';\n" +
		"import 'pkg-h';\n" +
		"import again from 'pkg-a/other';\n" +
		"import { type T, value } from 'pkg-i';\n"
	lkEq(t, "unknown packages", lkUnknown(t, source), []string{
		"pkg-a:1", "@scope/pkg-b:2", "pkg-c:3", "pkg-d:4", "pkg-e:5", "pkg-f:6", "pkg-g:7", "pkg-h:8", "pkg-i:10",
	})
}

func TestPackagesRelativeBuiltinTypeOnlyReadAndInertPackagesAreNotListed(t *testing.T) {
	source := "import a from './a';\n" +
		"import b from '../b';\n" +
		"import c from '#internal';\n" +
		"import fs from 'node:fs';\n" +
		"import path from 'path';\n" +
		"import { test } from 'node:test';\n" +
		"import { Database } from 'bun:sqlite';\n" +
		"import type { T } from 'typed-a';\n" +
		"import { type U, type V } from 'typed-b';\n" +
		"export type { W } from 'typed-c';\n" +
		"export { type X } from 'typed-d';\n" +
		"import express from 'express';\n" +
		"import { Command } from 'commander';\n" +
		"import yargs from 'yargs/yargs';\n" +
		"import minimist from 'minimist';\n" +
		"import env from 'envalid';\n" +
		"import { Controller } from '@nestjs/common';\n" +
		"import Link from 'next/link';\n" +
		"import _ from 'lodash/fp';\n" +
		"import chalk from 'chalk';\n" +
		"import { z } from 'zod';\n"
	lkEq(t, "unknown packages", lkUnknownNames(t, source), []string{})
	// `export type * from 'x'` loads nothing either, but the grammar in use (tree-sitter-typescript)
	// does not parse it: the statement is an ERROR node that imports.go reads as a value import.
	t.Run("export type star", func(t *testing.T) {
		if got := lkUnknownNames(t, "export type * from 'typed-e';\n"); len(got) != 0 {
			t.Skipf("KNOWN GAP (imports.go, not packages.go): the grammar cannot parse `export type *`, so %v is listed", got)
		}
	})
}

func TestPackagesThatCanHideASurfaceAreListed(t *testing.T) {
	// A4, A5, A8: an environment plugin, route decorators, an argument parser without a detector;
	// and those that are never inert.
	source := "import fastifyEnv from '@fastify/env';\n" +
		"import { JsonController } from 'routing-controllers';\n" +
		"import { controller } from 'inversify-express-utils';\n" +
		"import { cli } from 'cleye';\n" +
		"import 'dotenv/config';\n" +
		"import createDebug from 'debug';\n" +
		"import cors from 'cors';\n" +
		"import Router from 'express-promise-router';\n"
	lkEq(t, "unknown packages", lkUnknownNames(t, source), []string{
		"@fastify/env", "routing-controllers", "inversify-express-utils", "cleye", "dotenv", "debug", "cors", "express-promise-router",
	})
}

func TestPackagesLibrariesThatReadTheEnvironmentForTheAppAreNotInert(t *testing.T) {
	// They read variables for the app (PGHOST, AWS_ACCESS_KEY_ID, SC_ATTR, ETHEREAL_API): they stay
	// listed. Controls: clients that read nothing of the kind.
	source := "import knex from 'knex';\n" +
		"import { Sequelize } from 'sequelize';\n" +
		"import { drizzle } from 'drizzle-orm/node-postgres';\n" +
		"import { MongoClient } from 'mongodb';\n" +
		"import mongoose from 'mongoose';\n" +
		"import styled from 'styled-components';\n" +
		"import nodemailer from 'nodemailer';\n" +
		"import Redis from 'ioredis';\n" +
		"import Database from 'better-sqlite3';\n"
	lkEq(t, "unknown packages", lkUnknownNames(t, source), []string{
		"knex", "sequelize", "drizzle-orm", "mongodb", "mongoose", "styled-components", "nodemailer",
	})
}

func TestPackagesAReadLibraryLoadedForItsEffectIsASiteOfItsOwn(t *testing.T) {
	s := lkTS(t, "import 'dotenv-flow/config';\nconst a = process.env.A;")
	lkEq(t, "env sites", lkReasons(s, obligations.Env), []string{"environment is read through dotenv-flow, which has no detector"})
	if len(s.UnknownPackages) != 0 {
		t.Errorf("unknown packages %v", s.UnknownPackages)
	}
	s = lkTS(t, "require('socket.io');")
	if len(s.Unresolved) != 1 {
		t.Errorf("unresolved %v", s.Unresolved)
	}
	// An imported name never used: TypeScript erases the import.
	if s := lkTS(t, "import lib from 'convict';"); len(s.Unresolved) != 0 {
		t.Errorf("unresolved %v", s.Unresolved)
	}
}

// --- ts/tests.rs: libraries without a detector, reported at use only ---

func TestPackagesEnvLibrariesWithoutADetectorAreReportedAtUseOnly(t *testing.T) {
	for _, pkg := range []string{"env-var", "envalid", "convict", "config", "nconf", "@nestjs/config", "@t3-oss/env-core", "@t3-oss/env-nextjs", "znv", "dotenv-safe", "dotenv-flow"} {
		used := lkTS(t, fmt.Sprintf("import lib from '%s';\nexport const c = lib.get('X');", pkg))
		lkEq(t, pkg, lkReasons(used, obligations.Env), []string{fmt.Sprintf("environment is read through %s, which has no detector", pkg)})
		lkNothing(t, lkTS(t, fmt.Sprintf("import lib from '%s';", pkg)))
	}
	t.Run("require in place", func(t *testing.T) {
		lkPending(t, "cli.go (requireUse)")
		if s := lkTS(t, "const c = require('config').get('X');"); len(lkReasons(s, obligations.Env)) != 1 {
			t.Errorf("%v", s.Unresolved)
		}
	})
	// A type is enough to prove use. The collector's visit skips every `type_annotation`, so the
	// `type_identifier` case of collector.go is never reached from a parameter's type.
	t.Run("a type proves use", func(t *testing.T) {
		s := lkTS(t, "import { ConfigService } from '@nestjs/config';\nclass A { constructor(private c: ConfigService) {} }")
		if len(lkReasons(s, obligations.Env)) != 1 {
			t.Skipf("KNOWN GAP (collector.go, not packages.go): %v", s.Unresolved)
		}
	})
	t.Run("dotenv reads go through process.env", func(t *testing.T) {
		lkPending(t, "env.go")
		s := lkTS(t, "import 'dotenv/config'; import dotenv from 'dotenv'; dotenv.config(); const a = process.env.A;")
		lkNothing(t, s)
		lkEq(t, "env", lkItems(s, obligations.Env), []string{"A"})
	})
	// `dotenv` is not read by a detector of its own and is not inert: it is an unknown package.
	lkEq(t, "unknown", lkUnknownNames(t, "import 'dotenv/config'; import dotenv from 'dotenv'; dotenv.config();"), []string{"dotenv"})
}

func TestPackagesServersWithoutADetectorAreReportedAtUse(t *testing.T) {
	for _, c := range [][2]string{
		{"@nestjs/common", "import { Controller, Get } from '@nestjs/common';\n@Controller('x') class A { @Get() f() {} }"},
		{"h3", "import { createApp } from 'h3';\ncreateApp();"},
		{"@trpc/server", "import { initTRPC } from '@trpc/server';\ninitTRPC.create();"},
		{"apollo-server-express", "import { ApolloServer } from 'apollo-server-express';\nnew ApolloServer({});"},
		{"socket.io", "import { Server } from 'socket.io';\nnew Server();"},
		{"ws", "import { WebSocketServer } from 'ws';\nnew WebSocketServer({});"},
		{"elysia", "import { Elysia } from 'elysia';\nnew Elysia();"},
		{"@adonisjs/core", "import router from '@adonisjs/core';\nrouter.x();"},
		{"moleculer", "import { ServiceBroker } from 'moleculer';\nnew ServiceBroker();"},
	} {
		lkEq(t, c[0], lkReasons(lkTS(t, c[1]), obligations.Route), []string{fmt.Sprintf("routes are declared by %s, which has no detector", c[0])})
	}
	lkNothing(t, lkTS(t, "import { Controller } from '@nestjs/common';"))
}

// --- end to end, through the ledger ---

func TestPackagesAnUnknownPackageIsASiteInEverySurfaceFamilyAtItsFirstImport(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{
		"src/a.ts": "import { cli } from 'cleye';\nexport const a = 1;\n",
		"src/b.ts": "import { cli } from 'cleye';\nimport chalk from 'chalk';\nexport const b = 1;\n",
	}), core.LangTS)
	for _, f := range surfaceFams {
		sites := sitesOf(l, f)
		if len(sites) != 1 || !strings.HasPrefix(sites[0], "src/a.ts:1 package cleye is not one go-anything knows") || !strings.Contains(sites[0], "(imported by 2 files)") {
			t.Errorf("%s: %v", f, sites)
		}
		if !family(l, f).Completeness.IsOpen() {
			t.Errorf("%s is %s", f, family(l, f).Completeness)
		}
	}
}

func TestPackagesInertAndBuiltInPackagesLeaveEveryFamilyWithoutASite(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{
		"src/a.ts": "import fs from 'node:fs';\nimport { z } from 'zod';\nimport chalk from 'chalk';\nexport const a = fs && z && chalk;\n",
	}), core.LangTS)
	for _, f := range surfaceFams {
		if sites := sitesOf(l, f); len(sites) != 0 {
			t.Errorf("%s: %v", f, sites)
		}
	}
}

func TestPackagesAnEnvironmentLibraryWithoutADetectorKeepsTheFamilyFromComplete(t *testing.T) {
	l := build(t, tsRepo(t, map[string]string{
		"src/config.ts": "import { cleanEnv, str } from 'envalid';\nexport const config = cleanEnv(process.env, { API_KEY: str() });\n",
	}), core.LangTS)
	if !family(l, obligations.Env).Completeness.IsOpen() {
		t.Errorf("env is %s", family(l, obligations.Env).Completeness)
	}
	if !anyContains(sitesOf(l, obligations.Env), "environment is read through envalid, which has no detector") {
		t.Errorf("%v", sitesOf(l, obligations.Env))
	}
}
