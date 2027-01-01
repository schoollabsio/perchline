// Regression tests for the shared API token holder: the value lives in memory for
// the session, is attached to every request, and never reaches long-lived
// on-disk state.
import { afterEach, describe, expect, it } from 'vitest'
import {
  clearAPIToken,
  getAPIToken,
  hasAPIToken,
  setAPIToken,
  subscribeAPIToken,
} from './apitoken'

describe('apitoken', () => {
  afterEach(() => {
    // Leave no credential behind for the next test.
    clearAPIToken()
  })

  it('starts with no token', () => {
    expect(getAPIToken()).toBe('')
    expect(hasAPIToken()).toBe(false)
  })

  it('stores the token for the session and reports it', () => {
    setAPIToken('  secret-token  ')
    // Surrounding space is trimmed, so a paste never carries an invisible newline.
    expect(getAPIToken()).toBe('secret-token')
    expect(hasAPIToken()).toBe(true)
  })

  it('clears the token', () => {
    setAPIToken('secret-token')
    clearAPIToken()
    expect(getAPIToken()).toBe('')
    expect(hasAPIToken()).toBe(false)
  })

  it('treats an empty or whitespace value as no token', () => {
    setAPIToken('secret-token')
    setAPIToken('   ')
    expect(getAPIToken()).toBe('')
  })

  it('notifies subscribers when the token changes', () => {
    let seen = 0
    const unsubscribe = subscribeAPIToken(() => {
      seen += 1
    })
    setAPIToken('secret-token')
    expect(seen).toBe(1)
    // Setting the same value again is not a change, so no extra notification.
    setAPIToken('secret-token')
    expect(seen).toBe(1)
    unsubscribe()
    setAPIToken('another-token')
    expect(seen).toBe(1)
  })

  it('never writes the token to long-lived storage', () => {
    // The holder is the only place the value lives: nothing here touches
    // localStorage, sessionStorage, or a cookie.
    setAPIToken('secret-token')
    expect(globalThis.localStorage.length).toBe(0)
    expect(globalThis.sessionStorage.length).toBe(0)
    expect(document.cookie).toBe('')
  })
})