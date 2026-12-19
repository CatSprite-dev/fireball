import assert from 'node:assert/strict'
import {test} from 'node:test'
import {runnerImport} from 'vite'

const {module: {createUpdateFlow}} = await runnerImport('/src/updateFlow.ts')
const release = {version: '2.0.0-beta.2'}

test('startup without a new version stays quiet', async () => {
  const flow = createUpdateFlow({check: async () => null, install: assert.fail})
  await flow.check(false)
  assert.equal(flow.state.value.kind, 'idle')
  await flow.check()
  assert.equal(flow.state.value.kind, 'current')
})

test('checking and declining do not start an install', async () => {
  const flow = createUpdateFlow({check: async () => release, install: assert.fail})
  await flow.check(false)
  assert.deepEqual(flow.state.value, {kind: 'offer', version: release.version})
  flow.dismiss()
  await flow.accept()
  assert.equal(flow.state.value.kind, 'idle')
})

test('consent installs the displayed version once and accepts progress only during the update', async () => {
  let done
  const payloads = []
  const flow = createUpdateFlow({
    check: async () => release,
    install: version => {
      payloads.push(version)
      return new Promise(resolve => { done = resolve })
    },
  })
  await flow.check(false)
  flow.progress({stage: 'restart', percent: 100})
  assert.equal(flow.state.value.kind, 'offer')
  const installing = flow.accept()
  await flow.accept()
  await flow.check()
  flow.dismiss()
  assert.deepEqual(payloads, [release.version])
  flow.progress({stage: 'download', percent: 45.4})
  assert.equal(flow.state.value.percent, 45)
  flow.progress({stage: 'download', percent: -1})
  assert.equal(flow.state.value.percent, null)
  flow.progress({stage: 'verify'})
  flow.progress({stage: 'download', percent: 100}) // поздний сетевой прогресс
  assert.equal(flow.state.value.stage, 'verify')
  done()
  await installing
  assert.equal(flow.state.value.stage, 'restart')
})

test('a failed check leaves startup unobstructed; a manual retry can recover', async () => {
  let available = false
  const flow = createUpdateFlow({
    check: async () => {
      if (!available) throw new Error('test network details')
      return release
    },
    install: assert.fail,
  })
  await flow.check(false)
  assert.equal(flow.state.value.kind, 'idle')
  await flow.check()
  assert.equal(flow.state.value.kind, 'error')
  assert.equal(flow.state.value.message.includes('test network details'), false)
  available = true
  await flow.check()
  assert.equal(flow.state.value.kind, 'offer')
})

test('unsupported builds explain the limitation only after a manual check', async () => {
  const flow = createUpdateFlow({
    check: async () => { throw new Error('UPDATE_UNSUPPORTED') },
    install: assert.fail,
  })
  await flow.check(false)
  assert.equal(flow.state.value.kind, 'idle')
  await flow.check()
  assert.deepEqual(flow.state.value, {kind: 'error', message: 'В этой сборке автообновление недоступно.'})
})

test('retry after an install error requires a fresh check and explicit consent', async () => {
  let installs = 0
  const flow = createUpdateFlow({
    check: async () => release,
    install: async () => {
      installs++
      throw new Error('UPDATE_CONFIRM_AGAIN')
    },
  })
  await flow.check()
  await flow.accept()
  assert.equal(flow.state.value.kind, 'error')
  assert.match(flow.state.value.message, /версия изменилась/)
  await flow.accept()
  assert.equal(installs, 1)
  await flow.check()
  assert.equal(installs, 1)
  assert.equal(flow.state.value.kind, 'offer')
  await flow.accept()
  assert.equal(installs, 2)
})
