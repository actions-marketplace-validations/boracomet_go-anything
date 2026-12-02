#!/bin/sh
# A tool that reads and writes a project folder: rust-anything's tests/app_fresh.rs tool.
cat config.txt || exit 3
rm -rf stale
echo built > out.txt
cp keep.txt keep.tmp && mv keep.tmp keep.txt
