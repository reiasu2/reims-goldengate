import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { createRequire } from 'node:module';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const repoRoot = path.resolve(__dirname, '..');
const require = createRequire(import.meta.url);
const panel = require(path.join(repoRoot, 'panel', 'app.js'));

function createMockHost(handlers = {}) {
  const rpcCalls = [];
  const winListeners = new Set();

  const mockWin = {
    addEventListener(type, fn) {
      if (type === 'message') winListeners.add(fn);
    },
    removeEventListener(type, fn) {
      if (type === 'message') winListeners.delete(fn);
    },
  };

  function dispatchFromHost(data) {
    for (const fn of winListeners) {
      fn({ data });
    }
  }

  const mockParent = {
    postMessage(msg) {
      assert.equal(msg.type, 'reims:rpc');
      rpcCalls.push({ method: msg.method, params: msg.params });

      const handler = handlers[msg.method];
      Promise.resolve()
        .then(() => {
          if (!handler) throw new Error(`Unhandled RPC method: ${msg.method}`);
          return handler(msg.params, { dispatchFromHost });
        })
        .then((result) => {
          dispatchFromHost({
            type: 'reims:rpc-result',
            id: msg.id,
            ok: true,
            result,
          });
        })
        .catch((err) => {
          dispatchFromHost({
            type: 'reims:rpc-result',
            id: msg.id,
            ok: false,
            error: err && err.message ? err.message : String(err),
            errorDetail: err && err.detail ? err.detail : '',
          });
        });
    },
  };

  const bridge = panel.createBridgeClient(mockWin, mockParent);
  return { bridge, rpcCalls, dispatchFromHost };
}

function sampleStatus(overrides = {}) {
  return Object.assign({
    supported: true,
    reason: '',
    runtimeCommit: '3731afd',
    prebuiltKextsReady: true,
    prebuiltKextsReason: '',
    targetVersion: '27.2.1',
    targetBuild: '26B131',
    donorBuild: '25G342',
    minDiskSizeGiB: 80,
    minFreeSpaceGiB: 120,
    host: {
      os: 'windows',
      arch: 'amd64',
      logicalCPUs: 16,
      totalRAMGB: 32,
      gpus: [
        { name: 'NVIDIA GeForce RTX 4080', kind: 'discrete', compat: '' },
        { name: 'Microsoft Basic Render Driver', kind: 'virtual', compat: 'unsupported' },
      ],
    },
    donors: [
      {
        ref: { driver_id: 'macos', name: 'tahoe-donor' },
        name: 'tahoe-donor',
        state: 'stopped',
        sshUser: 'admin',
        macOSVersion: '26.1',
      },
    ],
    activeOperation: null,
  }, overrides);
}

test('static assets obey Reims-Go CSP and CSS safety rules', () => {
  const html = fs.readFileSync(path.join(repoRoot, 'panel', 'index.html'), 'utf8');
  const css = fs.readFileSync(path.join(repoRoot, 'panel', 'styles.css'), 'utf8');
  const js = fs.readFileSync(path.join(repoRoot, 'panel', 'app.js'), 'utf8');

  for (const [name, content] of [['index.html', html], ['styles.css', css], ['app.js', js]]) {
    assert.equal(/https?:\/\//i.test(content), false, `${name} must not reference external http(s) URLs`);
  }
  const dynamicExecRe = new RegExp('\\b' + 'ev' + 'al\\s*\\(');
  assert.equal(dynamicExecRe.test(js), false, 'app.js must not use dynamic code execution');
  const dynamicFnRe = new RegExp('\\bnew\\s+' + 'Func' + 'tion\\b');
  assert.equal(dynamicFnRe.test(js), false, 'app.js must not construct functions dynamically');
  assert.equal(/@import\b/i.test(css), false, 'styles.css must not use @import');
  assert.equal(/\burl\s*\(/i.test(css), false, 'styles.css must not use url()');
  assert.equal(/<\/style/i.test(css), false, 'styles.css must not contain </style');
  assert.equal(/\bexpression\s*\(/i.test(css), false, 'styles.css must not use expression()');
});

test('bridge handshake follows hello -> events.subscribe -> status and handles theme/locale events', async () => {
  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.1.0', locale: 'en-US', dir: 'ltr' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command }) => {
      assert.equal(command, 'status');
      return sampleStatus();
    },
  });

  const ctrl = panel.createPanelController({ bridge: host.bridge, pollIntervalMs: 0 });
  await ctrl.init();

  assert.deepEqual(
    host.rpcCalls.map((c) => c.method),
    ['hello', 'events.subscribe', 'command.invoke'],
  );
  assert.deepEqual(host.rpcCalls[1].params, {
    events: ['task.updated', 'view.visibilityChanged'],
  });
  assert.deepEqual(host.rpcCalls[2].params, { command: 'status', args: {} });
  assert.equal(ctrl.getState().locale, 'en-US');
  assert.equal(ctrl.getState().donorName, 'tahoe-donor');
  assert.equal(ctrl.getState().cpus, 8);
  assert.equal(ctrl.getState().memGB, 16);

  // Live theme and locale updates via reims:event
  host.dispatchFromHost({
    type: 'reims:event',
    event: 'theme.changed',
    data: { appearance: 'dark', tokens: { '--accent': '#0a84ff' } },
  });
  host.dispatchFromHost({
    type: 'reims:event',
    event: 'locale.changed',
    data: { locale: 'zh-CN', dir: 'ltr' },
  });

  assert.equal(ctrl.getState().appearance, 'dark');
  assert.equal(ctrl.getState().locale, 'zh-CN');

  ctrl.destroy();
  host.bridge.destroy();
});

test('form validation enforces VM name, Windows reserved names, donor conflict, disk size, manifest signature, and import rules', () => {
  assert.equal(panel.validateVMName('macos-goldengate', { mode: 'build', donorName: 'tahoe-donor' }), '');
  assert.equal(panel.validateVMName('', { mode: 'build' }), 'invalid');
  assert.equal(panel.validateVMName('bad.', { mode: 'build' }), 'invalid');
  assert.equal(panel.validateVMName('a'.repeat(65), { mode: 'build' }), 'invalid');
  assert.equal(panel.validateVMName('CON', { mode: 'build' }), 'reserved');
  assert.equal(panel.validateVMName('nul.vm', { mode: 'build' }), 'reserved');
  assert.equal(panel.validateVMName('COM1', { mode: 'build' }), 'reserved');
  assert.equal(panel.validateVMName('Tahoe-Donor', { mode: 'build', donorName: 'tahoe-donor' }), 'sameAsDonor');
  assert.equal(panel.validateVMName('Tahoe-Donor', { mode: 'import', donorName: 'tahoe-donor' }), '');

  assert.equal(panel.validateSSHUser('admin_1', 'build'), '');
  assert.equal(panel.validateSSHUser('bad user!', 'build'), 'invalid');

  const baseState = {
    status: sampleStatus(),
    statusLoading: false,
    statusError: '',
    mode: 'build',
    name: 'macos-goldengate',
    donorName: 'tahoe-donor',
    sshUser: '',
    downloadIPSW: false,
    ipswInfo: null,
    releaseManifestFile: { id: 'grant-manifest', name: 'release.json' },
    releaseSigFile: null,
    allowUnsignedRelease: false,
    diskSizeGiB: 64,
    buildInjectGPU: true,
    importDiskFile: null,
    openCoreFile: null,
    efiDir: null,
    importInjectGPU: false,
    importTouched: true,
    operation: null,
  };

  let v = panel.validateForm(baseState);
  assert.equal(v.canSubmit, false);
  assert.equal(v.releaseSigError, 'required');
  assert.equal(v.diskSizeError, 'tooSmall');

  v = panel.validateForm({
    ...baseState,
    allowUnsignedRelease: true,
    diskSizeGiB: 128,
  });
  assert.equal(v.canSubmit, true);

  // Import mode: requires disk + (openCore or efiDir)
  const importBase = { ...baseState, mode: 'import' };
  v = panel.validateForm(importBase);
  assert.equal(v.canSubmit, false);
  assert.equal(v.importDiskError, 'required');
  assert.equal(v.importBootError, 'required');

  // Import mode: GPU inject requires efiDir
  v = panel.validateForm({
    ...importBase,
    importDiskFile: { id: 'g-disk', name: 'disk.qcow2' },
    openCoreFile: { id: 'g-oc', name: 'OpenCore.img' },
    importInjectGPU: true,
  });
  assert.equal(v.canSubmit, false);

  v = panel.validateForm({
    ...importBase,
    importDiskFile: { id: 'g-disk', name: 'disk.qcow2' },
    efiDir: { id: 'g-efi', name: 'EFI' },
    importInjectGPU: true,
  });
  assert.equal(v.canSubmit, true);
});

test('inspect-ipsw updates state and invalidates when IPSW changes or download toggles', async () => {
  const host = createMockHost({
    hello: () => ({ locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'file.pick': () => ({ id: 'grant-ipsw-1', name: 'UniversalMac_27.2.1_26B131_Restore.ipsw', size: 15000000000 }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'inspect-ipsw') {
        assert.deepEqual(args, { ipswId: 'grant-ipsw-1' });
        return {
          name: 'UniversalMac_27.2.1_26B131_Restore.ipsw',
          sizeBytes: 15000000000,
          version: '27.2.1',
          build: '26B131',
          supported: false,
          reason: 'build mismatch',
        };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const ctrl = panel.createPanelController({ bridge: host.bridge, pollIntervalMs: 0 });
  await ctrl.init();
  await ctrl.pickFile('ipswFile', 'pickIPSWTitle', '*.ipsw');
  await ctrl.inspectIPSW();

  assert.equal(ctrl.getState().ipswInfo.supported, false);
  assert.equal(panel.validateForm(ctrl.getState()).canSubmit, false);

  // Picking a new IPSW clears stale inspection result
  await ctrl.pickFile('ipswFile', 'pickIPSWTitle', '*.ipsw');
  assert.equal(ctrl.getState().ipswInfo, null);
  assert.equal(panel.validateForm(ctrl.getState()).canSubmit, true);

  ctrl.destroy();
  host.bridge.destroy();
});

test('build submission assembles exact RPC args, tracks task.updated, handles startError and retry-start', async () => {
  let resolveBuild;
  let buildArgs = null;
  let retryArgs = null;

  const host = createMockHost({
    hello: () => ({ locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'file.pickDirectory': ({ purpose }) => ({ id: `grant-${purpose}`, name: `${purpose}-dir`, isDir: true, purpose }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'build') {
        buildArgs = args;
        return new Promise((resolve) => {
          resolveBuild = resolve;
        });
      }
      if (command === 'retry-start') {
        retryArgs = args;
        return { ok: true, started: true, error: '' };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const ctrl = panel.createPanelController({
    bridge: host.bridge,
    pollIntervalMs: 0,
    generateOperationId: () => 'op-test-build-1',
  });
  await ctrl.init();
  await ctrl.pickDirectory('targetDir', 'pickTargetDirTitle', 'target');
  await ctrl.pickDirectory('workDir', 'pickWorkDirTitle', 'work');
  ctrl.getState().sshUser = 'builder';
  ctrl.getState().startAfter = true;

  const submitPromise = ctrl.submit();
  await new Promise((r) => setTimeout(r, 10));

  assert.deepEqual(buildArgs, {
    operationId: 'op-test-build-1',
    name: 'macos-goldengate',
    targetDirId: 'grant-target',
    donorRef: { driver_id: 'macos', name: 'tahoe-donor' },
    donorName: 'tahoe-donor',
    sshUser: 'builder',
    downloadIPSW: false,
    ipswId: '',
    kdkId: '',
    releaseManifestId: '',
    releaseSigId: '',
    allowUnsignedRelease: false,
    diskSizeGiB: 128,
    workDirId: 'grant-work',
    cpus: 8,
    memory: '16G',
    resolution: '1920x1080',
    gpu: 'auto',
    injectReimsGPU: true,
    start: true,
  });

  // Live task.updated progress event
  host.dispatchFromHost({
    type: 'reims:event',
    event: 'task.updated',
    data: {
      id: 'task-99',
      kind: 'plugin:reims.goldengate',
      operationId: 'op-test-build-1',
      status: 'running',
      step: 'assemble',
      percent: 64,
      message: 'Assembling disk image',
      cancelable: true,
    },
  });

  assert.equal(ctrl.getState().operation.step, 'assemble');
  assert.equal(ctrl.getState().operation.progress, 64);
  assert.equal(ctrl.getState().operation.taskId, 'task-99');

  // Complete with startError preserved
  resolveBuild({
    operationId: 'op-test-build-1',
    taskId: 'task-99',
    ref: { driver_id: 'macos', name: 'macos-goldengate' },
    name: 'macos-goldengate',
    dir: 'D:\\VMs\\macos-goldengate',
    diskPath: 'D:\\VMs\\macos-goldengate\\disk.qcow2',
    openCorePath: 'D:\\VMs\\macos-goldengate\\OpenCore.img',
    efiPath: 'D:\\VMs\\macos-goldengate\\EFI',
    startError: 'WHPX busy',
  });
  await submitPromise;

  assert.equal(ctrl.getState().operation.status, 'done');
  assert.equal(ctrl.getState().operation.result.startError, 'WHPX busy');
  assert.equal(ctrl.getState().startedVM, false);

  // Retry start
  await ctrl.retryStart();
  assert.deepEqual(retryArgs, { ref: { driver_id: 'macos', name: 'macos-goldengate' } });
  assert.equal(ctrl.getState().startedVM, true);
  assert.equal(ctrl.getState().operation.result.dir, 'D:\\VMs\\macos-goldengate');

  ctrl.destroy();
  host.bridge.destroy();
});

test('import submission assembles exact RPC args including OVMF and EFI dirs', async () => {
  let importArgs = null;
  const host = createMockHost({
    hello: () => ({ locale: 'en-US' }),
    'events.subscribe': () => ({ ok: true }),
    'file.pick': ({ pattern }) => {
      if (pattern.includes('vmdk')) return { id: 'grant-disk', name: 'macos27.qcow2' };
      return { id: 'grant-oc', name: 'OpenCore.img' };
    },
    'file.pickDirectory': ({ title, purpose }) => ({
      id: title.includes('OVMF') ? 'grant-ovmf' : 'grant-efi',
      name: title.includes('OVMF') ? 'OVMF' : 'EFI',
      isDir: true,
      purpose,
    }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'import') {
        importArgs = args;
        return {
          operationId: args.operationId,
          taskId: 'task-imp-1',
          ref: { driver_id: 'macos', name: args.name },
          name: args.name,
          dir: 'D:\\VMs\\imported-27',
          diskPath: 'D:\\VMs\\imported-27\\disk.qcow2',
          openCorePath: 'D:\\VMs\\imported-27\\OpenCore.img',
          efiPath: 'D:\\VMs\\imported-27\\EFI',
          startError: '',
        };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const ctrl = panel.createPanelController({
    bridge: host.bridge,
    pollIntervalMs: 0,
    generateOperationId: () => 'op-imp-1',
  });
  await ctrl.init();
  ctrl.setMode('import');
  ctrl.getState().name = 'imported-27';
  await ctrl.pickFile('importDiskFile', 'pickDiskTitle', '*.qcow2;*.img;*.vmdk;*.raw');
  await ctrl.pickFile('openCoreFile', 'pickOpenCoreTitle', '*.qcow2;*.img;*.raw');
  await ctrl.pickDirectory('ovmfDir', 'pickOVMFTitle', 'efi');
  await ctrl.pickDirectory('efiDir', 'pickEFITitle', 'efi');
  ctrl.getState().importInjectGPU = true;

  await ctrl.submit();
  assert.deepEqual(importArgs, {
    operationId: 'op-imp-1',
    name: 'imported-27',
    targetDirId: '',
    diskId: 'grant-disk',
    openCoreId: 'grant-oc',
    efiDirId: 'grant-efi',
    ovmfDirId: 'grant-ovmf',
    ipswId: '',
    cpus: 8,
    memory: '16G',
    resolution: '1920x1080',
    gpu: 'auto',
    injectReimsGPU: true,
    start: false,
  });
  assert.equal(ctrl.getState().operation.status, 'done');

  ctrl.destroy();
  host.bridge.destroy();
});

test('cancel invokes cancel command once and transitions to canceled state', async () => {
  let rejectBuild;
  let cancelCalls = 0;

  const host = createMockHost({
    hello: () => ({ locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'build') {
        return new Promise((_, reject) => {
          rejectBuild = reject;
        });
      }
      if (command === 'cancel') {
        cancelCalls += 1;
        assert.deepEqual(args, { operationId: 'op-cancel-1' });
        return { ok: true, operationId: 'op-cancel-1', status: 'canceling' };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const ctrl = panel.createPanelController({
    bridge: host.bridge,
    pollIntervalMs: 0,
    generateOperationId: () => 'op-cancel-1',
  });
  await ctrl.init();

  const submitPromise = ctrl.submit();
  await new Promise((r) => setTimeout(r, 10));

  // Trigger cancel twice concurrently — second call must be ignored while canceling
  await Promise.all([ctrl.cancel(), ctrl.cancel()]);
  assert.equal(cancelCalls, 1);
  assert.equal(ctrl.getState().canceling, true);

  rejectBuild(new Error('context canceled'));
  await submitPromise;

  assert.equal(ctrl.getState().operation.status, 'canceled');
  assert.equal(ctrl.getState().canceling, false);

  ctrl.destroy();
  host.bridge.destroy();
});

test('reopening panel restores status.activeOperation automatically and syncs operation-status', async () => {
  let pollCount = 0;
  const host = createMockHost({
    hello: () => ({ locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') {
        return sampleStatus({
          activeOperation: {
            operationId: 'op-resumed-1',
            taskId: 'task-resumed-1',
            mode: 'build',
            vmName: 'macos-resumed',
            status: 'running',
            step: 'prepare',
            progress: 35,
            message: 'Preparing donor VM',
            cancelable: true,
            error: '',
            errorDetail: '',
            result: null,
          },
        });
      }
      if (command === 'operation-status') {
        pollCount += 1;
        assert.deepEqual(args, { operationId: 'op-resumed-1' });
        return {
          operation: {
            operationId: 'op-resumed-1',
            taskId: 'task-resumed-1',
            mode: 'build',
            vmName: 'macos-resumed',
            status: 'running',
            step: 'upload',
            progress: 82,
            message: 'Registering VM',
            cancelable: false,
            error: '',
            errorDetail: '',
            result: null,
          },
        };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const ctrl = panel.createPanelController({ bridge: host.bridge, pollIntervalMs: 0 });
  await ctrl.init();

  assert.equal(ctrl.getState().operation.operationId, 'op-resumed-1');
  assert.equal(ctrl.getState().operation.step, 'prepare');
  assert.equal(ctrl.getState().operation.progress, 35);

  await ctrl.pollOperationStatus();
  assert.equal(pollCount, 1);
  assert.equal(ctrl.getState().operation.step, 'upload');
  assert.equal(ctrl.getState().operation.progress, 82);
  assert.equal(ctrl.getState().operation.cancelable, false);

  ctrl.destroy();
  host.bridge.destroy();
});
