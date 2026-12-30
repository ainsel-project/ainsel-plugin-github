/**
 * SettingsPage holds the plugin's one setting: the AInsel groups it observes.
 * The plugin only observes — every figure on the Live and Work pages is read
 * from the agents of the observed groups — so this list is what decides what any
 * page shows, and this page is where it is set (the MCP tool `observe_update`
 * writes the same list).
 *
 * The page is a draft editor over the stored list: GET /observe loads the names,
 * an admin adds (picked from the groups the hub lists for the caller — the hub
 * resolved them onto the plugin context, which is the only group list the UI
 * ever sees; a free-text field is the fallback when that list runs out, because
 * the plugin cannot read the hub's group route itself) or removes a name, and
 * Save sends the whole list with PUT /observe. The server is the authority on
 * the gate: a non-admin's save comes back 403, shown as it arrived, and nothing
 * stored moves. Every name is stored as given, and a group no agent is visible
 * in comes back in the answer's warnings — a calm notice, not an error.
 *
 * A non-admin sees the list read-only: the context says who they are
 * (`user.isAdmin`), so the edit controls are not drawn rather than drawn and
 * refused. The refusal is still the backstop — the manifest's page visibility is
 * not a security boundary, the server's gate is.
 */

import { useEffect, useState } from 'react'
import { asApiError, getObserve, putObserve } from './api'
import { Button, Field, Input, Notice, Panel, Select, usePluginContext } from '@ainsel/plugin-sdk'

export function SettingsPage() {
  const { api, user } = usePluginContext()

  // The stored list, or null while it loads; the draft is what Save would send.
  const [stored, setStored] = useState<string[] | null>(null)
  const [draft, setDraft] = useState<string[]>([])
  const [warnings, setWarnings] = useState<string[]>([])
  const [picked, setPicked] = useState('')
  const [loadError, setLoadError] = useState<string | null>(null)
  const [saveError, setSaveError] = useState<string | null>(null)
  const [saved, setSaved] = useState(false)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    let current = true
    getObserve(api)
      .then((response) => {
        if (!current) return
        setStored(response.groups)
        setDraft(response.groups)
        setWarnings(response.warnings ?? [])
      })
      .catch((err) => {
        if (current) setLoadError(asApiError(err).message ?? 'Could not load the observed groups.')
      })
    return () => {
      current = false
    }
  }, [api])

  const isAdmin = user.isAdmin
  const dirty = stored !== null && draft.join('\u0000') !== stored.join('\u0000')

  // The add control draws over the groups the hub lists for the caller, less the
  // ones the draft already holds; a name typed by hand is accepted as given.
  const available = user.groups.map((group) => group.name).filter((name) => !draft.includes(name))

  function addGroup() {
    const name = picked.trim()
    if (name === '' || draft.includes(name)) return
    setDraft([...draft, name])
    setPicked('')
    setSaved(false)
    setSaveError(null)
    setWarnings([])
  }

  function removeGroup(name: string) {
    setDraft(draft.filter((group) => group !== name))
    setSaved(false)
    setSaveError(null)
    setWarnings([])
  }

  function discard() {
    if (stored === null) return
    setDraft(stored)
    setPicked('')
    setSaveError(null)
    setSaved(false)
    // The warnings belong to what is stored, so they come back with it.
    getObserve(api)
      .then((response) => setWarnings(response.warnings ?? []))
      .catch(() => setWarnings([]))
  }

  function save() {
    setSaving(true)
    setSaveError(null)
    setSaved(false)
    putObserve(api, draft)
      .then((response) => {
        setStored(response.groups)
        setDraft(response.groups)
        setWarnings(response.warnings ?? [])
        setSaved(true)
      })
      .catch((err) => {
        const failure = asApiError(err)
        setSaveError(failure.message ?? 'Could not save the observed groups.')
      })
      .finally(() => setSaving(false))
  }

  const addField = (
    <Field
      label="Group to observe"
      htmlFor="github-observe-add"
      hint={
        available.length > 0
          ? undefined
          : 'No further groups are listed for you — type the name. A group no agent is visible in is saved with a warning.'
      }
    >
      {available.length > 0 ? (
        <Select
          id="github-observe-add"
          value={picked}
          onChange={setPicked}
          emptyLabel="Choose a group"
          options={available.map((name) => ({ value: name, label: name }))}
        />
      ) : (
        <Input
          id="github-observe-add"
          value={picked}
          onChange={(event: { target: { value: string } }) => setPicked(event.target.value)}
          placeholder="group name"
        />
      )}
    </Field>
  )

  return (
    <Panel className="github-settings" title="Settings">
      <div className="stack gap-sm">
        <p className="text-soft" style={{ fontSize: 14, maxWidth: 640 }}>
          The AInsel groups whose agents' work this plugin shows. Set them here or over MCP (
          <code className="github-settings-code">observe_update</code>); a change applies at once,
          no restart.
        </p>

        {loadError !== null ? (
          <Notice variant="err">{loadError}</Notice>
        ) : stored === null ? (
          <p className="github-settings-status text-muted">Loading...</p>
        ) : (
          <>
            {draft.length === 0 ? (
              <p className="text-muted" style={{ fontSize: 14 }}>
                No groups are observed yet — this plugin shows no work.
              </p>
            ) : (
              <ul
                className="github-settings-list stack gap-xs"
                style={{ padding: 0, listStyle: 'none' }}
              >
                {draft.map((name) => (
                  <li key={name} className="cluster gap-sm between">
                    <span
                      className="github-settings-name"
                      style={{ fontVariantNumeric: 'tabular-nums' }}
                    >
                      {name}
                    </span>
                    {isAdmin ? (
                      <Button className="github-settings-remove" onClick={() => removeGroup(name)}>
                        {`Remove ${name}`}
                      </Button>
                    ) : null}
                  </li>
                ))}
              </ul>
            )}

            {isAdmin ? (
              <div className="cluster gap-sm" style={{ alignItems: 'flex-end' }}>
                <div style={{ flex: '1 1 240px', minWidth: 0 }}>{addField}</div>
                <Button
                  className="github-settings-add"
                  onClick={addGroup}
                  disabled={picked.trim() === '' || draft.includes(picked.trim())}
                >
                  Add
                </Button>
              </div>
            ) : (
              <p className="text-muted" style={{ fontSize: 14 }}>
                Only an admin can change the observed groups.
              </p>
            )}

            {isAdmin ? (
              <div className="cluster gap-sm">
                <Button className="github-settings-save" onClick={save} disabled={!dirty || saving}>
                  {saving ? 'Saving...' : 'Save'}
                </Button>
                <Button onClick={discard} disabled={!dirty || saving}>
                  Discard
                </Button>
                {saved ? (
                  <span className="text-muted" style={{ fontSize: 13 }}>
                    Saved.
                  </span>
                ) : null}
              </div>
            ) : null}

            {saveError !== null ? <Notice variant="err">{saveError}</Notice> : null}
            {warnings.length > 0 ? (
              <Notice variant="info">
                <div className="stack gap-xs">
                  {warnings.map((warning) => (
                    <span key={warning} style={{ fontSize: 13 }}>
                      {warning}
                    </span>
                  ))}
                </div>
              </Notice>
            ) : null}
          </>
        )}
      </div>
    </Panel>
  )
}
