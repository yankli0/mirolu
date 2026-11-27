#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${REPO_ROOT}"

INSTALL_DIR="${INSTALL_DIR:-${HOME}/.local/bin}"
export INSTALL_DIR

mise run install

case ":${PATH}:" in
  *":${INSTALL_DIR}:"*) ;;
  *) echo "Note: add ${INSTALL_DIR} to your PATH to run 'mirolu' directly." ;;
esac
