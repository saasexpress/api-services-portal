#!/bin/bash
set -eu

# Compose waits for Portal seeding and the provisioner before starting Cypress.
cd /e2e
if [[ -z "${BROWSER:-}" && "$(uname -m)" == "aarch64" ]]; then
    export BROWSER=electron
fi

if [[ "${RUN_ENV:-}" == "prod" ]]; then
    exec npm run cy:run:rcd:html
fi
exec npm run cy:run:html
