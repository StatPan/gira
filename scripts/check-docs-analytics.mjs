#!/usr/bin/env node

import fs from 'node:fs'
import path from 'node:path'
import {
  ANALYTICS_LOADER_ATTRIBUTE,
  BEACON_SCRIPT_URL,
  resolveAnalyticsToken
} from '../docs-site/.vitepress/analytics.mjs'

function htmlFiles(directory) {
  const files = []
  for (const entry of fs.readdirSync(directory, { withFileTypes: true })) {
    const full = path.join(directory, entry.name)
    if (entry.isDirectory()) files.push(...htmlFiles(full))
    else if (entry.isFile() && entry.name.endsWith('.html')) files.push(full)
  }
  return files
}

const siteRoot = path.resolve(process.argv[2] || 'site')
const analyticsEnabled = resolveAnalyticsToken(process.env) !== null

if (!fs.existsSync(siteRoot) || !fs.statSync(siteRoot).isDirectory()) {
  console.error(`docs analytics: site directory not found: ${siteRoot}`)
  process.exit(1)
}

const files = htmlFiles(siteRoot)
if (files.length === 0) {
  console.error(`docs analytics: no HTML files found in ${siteRoot}`)
  process.exit(1)
}

let errorCount = 0
for (const file of files) {
  const text = fs.readFileSync(file, 'utf8')
  const loaderCount = text.split(ANALYTICS_LOADER_ATTRIBUTE).length - 1
  const relative = path.relative(siteRoot, file)
  if (analyticsEnabled) {
    if (loaderCount !== 1) {
      console.error(`docs analytics: expected 1 guarded loader in ${relative}, found ${loaderCount}`)
      errorCount += 1
    }
  } else if (loaderCount !== 0 || text.includes(BEACON_SCRIPT_URL)) {
    console.error(`docs analytics: unexpected analytics markup in ${relative} without a configured token`)
    errorCount += 1
  }
}

if (errorCount) {
  process.exitCode = 1
} else {
  const state = analyticsEnabled ? 'enabled' : 'disabled'
  console.log(`docs analytics: checked ${files.length} pages (${state})`)
}
