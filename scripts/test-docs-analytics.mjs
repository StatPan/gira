#!/usr/bin/env node

import assert from 'node:assert/strict'
import vm from 'node:vm'
import {
  ANALYTICS_BEACON_ATTRIBUTE,
  ANALYTICS_LOADER_ATTRIBUTE,
  ANALYTICS_TOKEN_ENV,
  BEACON_SCRIPT_URL,
  PROD_ORIGIN,
  buildAnalyticsHead,
  resolveAnalyticsToken
} from '../docs-site/.vitepress/analytics.mjs'

function createDocument(existingScripts = []) {
  const appended = []
  const scripts = [...existingScripts]

  function matches(script, selector) {
    const presence = selector.match(/^script\[([^\]=]+)\]$/)
    if (presence) return Object.hasOwn(script.attributes, presence[1])
    const value = selector.match(/^script\[([^\]=]+)="([^"]*)"\]$/)
    if (value) return script.attributes[value[1]] === value[2]
    throw new Error(`unsupported selector: ${selector}`)
  }

  return {
    appended,
    head: {
      appendChild(node) {
        appended.push(node)
        scripts.push(node)
      }
    },
    createElement(tagName) {
      return {
        tagName: tagName.toUpperCase(),
        attributes: {},
        setAttribute(name, value) {
          this.attributes[name] = String(value)
        }
      }
    },
    querySelector(selector) {
      return scripts.find((script) => matches(script, selector)) || null
    }
  }
}

function executeLoader(code, origin, document) {
  const context = {
    window: { location: { origin } },
    document
  }
  vm.runInNewContext(code, context)
  return context.window
}

const head = buildAnalyticsHead({ [ANALYTICS_TOKEN_ENV]: 'test-token' })
assert.equal(head.length, 1)
const [tagName, attributes, loaderCode] = head[0]
assert.equal(tagName, 'script')
assert.equal(attributes[ANALYTICS_LOADER_ATTRIBUTE], 'true')
assert.equal(typeof loaderCode, 'string')

const document = createDocument()
const windowObject = executeLoader(loaderCode, PROD_ORIGIN, document)
assert.equal(document.appended.length, 1)
const beacon = document.appended[0]
assert.equal(beacon.tagName, 'SCRIPT')
assert.equal(beacon.attributes.type, 'module')
assert.equal(beacon.attributes.src, BEACON_SCRIPT_URL)
assert.equal(beacon.attributes[ANALYTICS_BEACON_ATTRIBUTE], '')
assert.deepEqual(JSON.parse(beacon.attributes['data-cf-beacon']), { token: 'test-token' })
assert.equal(windowObject.__giraCfWebAnalyticsLoaded, true)

// Re-running the loader on the same document must not add another beacon.
executeLoader(loaderCode, PROD_ORIGIN, document)
assert.equal(document.appended.length, 1)

// A pre-existing beacon script, such as an automatic Cloudflare injection,
// prevents the manual loader from adding a duplicate.
const existingDocument = createDocument([
  { attributes: { src: BEACON_SCRIPT_URL } }
])
executeLoader(loaderCode, PROD_ORIGIN, existingDocument)
assert.equal(existingDocument.appended.length, 0)

// Only the exact production origin may request the beacon.
for (const origin of [
  'http://gira.statpan.com',
  'https://gira.statpan.com:8443',
  'https://preview.gira.statpan.com',
  'https://statpan.github.io',
  'http://localhost:4173'
]) {
  const otherDocument = createDocument()
  executeLoader(loaderCode, origin, otherDocument)
  assert.equal(otherDocument.appended.length, 0, `beacon loaded on ${origin}`)
}

// Missing, empty, and whitespace-only values disable analytics completely.
assert.deepEqual(buildAnalyticsHead({}), [])
assert.deepEqual(buildAnalyticsHead({ [ANALYTICS_TOKEN_ENV]: '' }), [])
assert.deepEqual(buildAnalyticsHead({ [ANALYTICS_TOKEN_ENV]: '  \n' }), [])
assert.equal(resolveAnalyticsToken({ [ANALYTICS_TOKEN_ENV]: ' abc_123-X.Y ' }), 'abc_123-X.Y')

// Malformed values fail closed without leaking the configured value.
for (const value of ['bad token', 'bad"token', '</script>', 'line\nbreak', 'bad<token']) {
  assert.throws(
    () => buildAnalyticsHead({ [ANALYTICS_TOKEN_ENV]: value }),
    (error) => {
      assert.match(error.message, new RegExp(ANALYTICS_TOKEN_ENV))
      assert.equal(error.message.includes(value), false)
      return true
    }
  )
}

console.log('docs analytics loader tests passed')
