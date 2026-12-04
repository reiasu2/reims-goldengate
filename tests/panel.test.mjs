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
      if (command === 'operation-status') {
        return {
          operation: {
            operationId: 'op-test-build-1',
            taskId: 'task-99',
            mode: 'build',
            vmName: 'macos-goldengate',
            status: 'running',
            step: 'assemble',
            progress: 50,
            message: 'Starting assembly',
            cancelable: true,
          },
        };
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

  // Sync operation-status to obtain authoritative taskId and 5-step phase
  await ctrl.pollOperationStatus();
  assert.equal(ctrl.getState().operation.taskId, 'task-99');
  assert.equal(ctrl.getState().operation.step, 'assemble');

  // Live task.updated progress event (host sends description text in step)
  host.dispatchFromHost({
    type: 'reims:event',
    event: 'task.updated',
    data: {
      id: 'task-99',
      kind: 'plugin:reims.goldengate',
      status: 'running',
      step: 'Assembling disk image',
      percent: 64,
      cancelable: true,
    },
  });

  assert.equal(ctrl.getState().operation.step, 'assemble');
  assert.equal(ctrl.getState().operation.message, 'Assembling disk image');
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

  // Retry start passes ref and operationId
  await ctrl.retryStart();
  assert.deepEqual(retryArgs, {
    ref: { driver_id: 'macos', name: 'macos-goldengate' },
    operationId: 'op-test-build-1',
  });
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

test('import validation requires OVMF for existing OpenCore without EFI rebuild and allows EFI-only (review #6)', () => {
  const importBase = {
    status: sampleStatus(),
    statusLoading: false,
    statusError: '',
    mode: 'import',
    name: 'macos-imported',
    donorName: '',
    sshUser: '',
    downloadIPSW: false,
    ipswFile: null,
    ipswInfo: null,
    releaseManifestFile: null,
    releaseSigFile: null,
    allowUnsignedRelease: false,
    diskSizeGiB: 128,
    buildInjectGPU: false,
    importDiskFile: { id: 'g-disk', name: 'disk.qcow2' },
    openCoreFile: null,
    ovmfDir: null,
    efiDir: null,
    importInjectGPU: false,
    importTouched: true,
    operation: null,
  };

  // Existing OpenCore image without OVMF and without EFI rebuild must be blocked
  let v = panel.validateForm({
    ...importBase,
    openCoreFile: { id: 'g-oc', name: 'OpenCore.img' },
  });
  assert.equal(v.ovmfRequired, true);
  assert.equal(v.importOvmfError, 'required');
  assert.equal(v.canSubmit, false);

  // OpenCore + EFI dir without GPU injection still does not rebuild OpenCore, so OVMF is required
  v = panel.validateForm({
    ...importBase,
    openCoreFile: { id: 'g-oc', name: 'OpenCore.img' },
    efiDir: { id: 'g-efi', name: 'EFI' },
    importInjectGPU: false,
  });
  assert.equal(v.ovmfRequired, true);
  assert.equal(v.importOvmfError, 'required');
  assert.equal(v.canSubmit, false);

  // Providing companion OVMF unblocks OpenCore image import
  v = panel.validateForm({
    ...importBase,
    openCoreFile: { id: 'g-oc', name: 'OpenCore.img' },
    ovmfDir: { id: 'g-ovmf', name: 'OVMF' },
  });
  assert.equal(v.ovmfRequired, true);
  assert.equal(v.importOvmfError, '');
  assert.equal(v.canSubmit, true);

  // OpenCore + EFI dir + GPU injection rebuilds via EFI, so OVMF is not required
  v = panel.validateForm({
    ...importBase,
    openCoreFile: { id: 'g-oc', name: 'OpenCore.img' },
    efiDir: { id: 'g-efi', name: 'EFI' },
    importInjectGPU: true,
  });
  assert.equal(v.ovmfRequired, false);
  assert.equal(v.importOvmfError, '');
  assert.equal(v.canSubmit, true);

  // EFI-only import without OVMF remains allowed
  v = panel.validateForm({
    ...importBase,
    efiDir: { id: 'g-efi', name: 'EFI' },
    importInjectGPU: false,
  });
  assert.equal(v.ovmfRequired, false);
  assert.equal(v.importOvmfError, '');
  assert.equal(v.canSubmit, true);
});

test('task.updated filters strictly by taskId, maps host step to message, and handles failed terminal state (review #7)', async () => {
  let resolveBuild;
  let opStatusCalls = 0;
  let nextStatusPayload = {
    operation: {
      operationId: 'op-task-7',
      taskId: 'task-build-7',
      mode: 'build',
      vmName: 'macos-goldengate',
      status: 'running',
      step: 'assemble',
      progress: 40,
      message: 'Starting donor assembly',
      cancelable: true,
    },
  };

  const host = createMockHost({
    hello: () => ({ locale: 'en-US' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'build') {
        return new Promise((resolve) => {
          resolveBuild = resolve;
        });
      }
      if (command === 'operation-status') {
        opStatusCalls += 1;
        return nextStatusPayload;
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const ctrl = panel.createPanelController({
    bridge: host.bridge,
    pollIntervalMs: 0,
    generateOperationId: () => 'op-task-7',
  });
  await ctrl.init();

  const submitPromise = ctrl.submit();
  await new Promise((r) => setTimeout(r, 10));

  // Before operation-status supplies taskId, unrelated plugin tasks (e.g. inspect-ipsw) must be ignored
  host.dispatchFromHost({
    type: 'reims:event',
    event: 'task.updated',
    data: {
      id: 'task-inspect-999',
      kind: 'plugin:reims.goldengate',
      status: 'running',
      step: 'Inspecting IPSW',
      percent: 90,
      cancelable: false,
    },
  });
  assert.equal(ctrl.getState().operation.taskId, '');
  assert.equal(ctrl.getState().operation.step, 'download');
  assert.equal(ctrl.getState().operation.message, '');
  assert.equal(ctrl.getState().operation.progress, 0);

  // Sync operation-status to acquire taskId and authoritative 5-stage step
  await ctrl.pollOperationStatus();
  assert.equal(ctrl.getState().operation.taskId, 'task-build-7');
  assert.equal(ctrl.getState().operation.step, 'assemble');

  // Unrelated taskId is still ignored
  host.dispatchFromHost({
    type: 'reims:event',
    event: 'task.updated',
    data: {
      id: 'task-other-1',
      kind: 'plugin:reims.goldengate',
      status: 'running',
      step: 'Other task description',
      percent: 12,
    },
  });
  assert.equal(ctrl.getState().operation.message, 'Starting donor assembly');
  assert.equal(ctrl.getState().operation.progress, 40);

  // Matching taskId maps host step description into op.message without clobbering 5-stage op.step
  host.dispatchFromHost({
    type: 'reims:event',
    event: 'task.updated',
    data: {
      id: 'task-build-7',
      kind: 'plugin:reims.goldengate',
      status: 'running',
      step: 'Assembling the attached target disk',
      percent: 68,
      cancelable: true,
    },
  });
  assert.equal(ctrl.getState().operation.step, 'assemble');
  assert.equal(ctrl.getState().operation.message, 'Assembling the attached target disk');
  assert.equal(ctrl.getState().operation.progress, 68);

  // Host terminal "failed" triggers operation-status sync and maps "failed" -> "error"
  nextStatusPayload = {
    operation: {
      operationId: 'op-task-7',
      taskId: 'task-build-7',
      mode: 'build',
      vmName: 'macos-goldengate',
      status: 'failed',
      step: 'assemble',
      progress: 68,
      message: 'Assembly failed',
      cancelable: false,
      error: 'Donor failed',
      errorDetail: 'ssh exit 1',
    },
  };
  host.dispatchFromHost({
    type: 'reims:event',
    event: 'task.updated',
    data: {
      id: 'task-build-7',
      kind: 'plugin:reims.goldengate',
      status: 'failed',
      step: 'Assembly failed',
      percent: 68,
      cancelable: false,
    },
  });
  await new Promise((r) => setTimeout(r, 15));
  assert.equal(opStatusCalls, 2);
  assert.equal(ctrl.getState().operation.status, 'error');
  assert.equal(ctrl.getState().operation.error, 'Donor failed');
  assert.equal(ctrl.getState().operation.errorDetail, 'ssh exit 1');

  resolveBuild({
    operationId: 'op-task-7',
    taskId: 'task-build-7',
    ref: { driver_id: 'macos', name: 'macos-goldengate' },
    name: 'macos-goldengate',
    dir: 'D:\\VMs\\macos-goldengate',
  });
  await submitPromise;

  ctrl.destroy();
  host.bridge.destroy();
});

test('delayed operation-status poll responses cannot overwrite terminal state or a newer operation (review #8)', async () => {
  let buildCount = 0;
  let resolveBuild;
  let resolveStalePoll;
  let opSeq = 0;

  const host = createMockHost({
    hello: () => ({ locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'build') {
        buildCount += 1;
        return new Promise((resolve) => {
          resolveBuild = resolve;
        });
      }
      if (command === 'operation-status') {
        return new Promise((resolve) => {
          resolveStalePoll = () => resolve({
            operation: {
              operationId: args.operationId,
              taskId: `task-${args.operationId}`,
              mode: 'build',
              vmName: 'macos-goldengate',
              status: 'running',
              step: 'assemble',
              progress: 55,
              message: 'Stale running snapshot',
              cancelable: true,
            },
          });
        });
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const ctrl = panel.createPanelController({
    bridge: host.bridge,
    pollIntervalMs: 0,
    generateOperationId: () => `op-race-${++opSeq}`,
  });
  await ctrl.init();

  // Case 1: operation completes before in-flight poll resolves
  const firstSubmit = ctrl.submit();
  await new Promise((r) => setTimeout(r, 10));
  const stalePollPromise = ctrl.pollOperationStatus();
  await new Promise((r) => setTimeout(r, 10));

  resolveBuild({
    operationId: 'op-race-1',
    taskId: 'task-op-race-1',
    ref: { driver_id: 'macos', name: 'macos-goldengate' },
    name: 'macos-goldengate',
    dir: 'D:\\VMs\\macos-goldengate',
  });
  await firstSubmit;
  assert.equal(ctrl.getState().operation.status, 'done');

  // Release delayed poll response from op-race-1
  resolveStalePoll();
  await stalePollPromise;
  assert.equal(ctrl.getState().operation.status, 'done');
  assert.equal(ctrl.getState().operation.progress, 100);
  assert.equal(panel.validateForm(ctrl.getState()).isRunning, false);

  // Case 2: delayed poll from op-race-2 resolves after user starts op-race-3
  ctrl.clearOperation();
  const secondSubmit = ctrl.submit();
  await new Promise((r) => setTimeout(r, 10));
  const secondStalePoll = ctrl.pollOperationStatus();
  await new Promise((r) => setTimeout(r, 10));
  const releaseSecondPoll = resolveStalePoll;

  resolveBuild({
    operationId: 'op-race-2',
    taskId: 'task-op-race-2',
    ref: { driver_id: 'macos', name: 'macos-goldengate' },
    name: 'macos-goldengate',
    dir: 'D:\\VMs\\macos-goldengate',
  });
  await secondSubmit;
  ctrl.clearOperation();

  const thirdSubmit = ctrl.submit();
  await new Promise((r) => setTimeout(r, 10));
  assert.equal(ctrl.getState().operation.operationId, 'op-race-3');

  releaseSecondPoll();
  await secondStalePoll;
  assert.equal(ctrl.getState().operation.operationId, 'op-race-3');
  assert.equal(ctrl.getState().operation.status, 'running');
  assert.equal(ctrl.getState().operation.progress, 0);

  resolveBuild({
    operationId: 'op-race-3',
    taskId: 'task-op-race-3',
    ref: { driver_id: 'macos', name: 'macos-goldengate' },
    name: 'macos-goldengate',
    dir: 'D:\\VMs\\macos-goldengate',
  });
  await thirdSubmit;
  assert.equal(buildCount, 3);

  ctrl.destroy();
  host.bridge.destroy();
});

test('KDK and release manifest UI hints specify local Tahoe 25G342 KDK and cache/source-inputs (review #10)', () => {
  for (const locale of ['zh-CN', 'en-US']) {
    const kdkDesc = panel.translate(locale, 'fieldKDKDesc', { donorBuild: '25G342' });
    assert.ok(kdkDesc.includes('25G342'), `${locale} fieldKDKDesc must mention donorBuild 25G342`);
    assert.ok(
      kdkDesc.includes('Kernel_Debug_Kit_26.7.3_build_25G342.dmg'),
      `${locale} fieldKDKDesc must mention exact KDK filename`,
    );
    const manifestDesc = panel.translate(locale, 'fieldReleaseManifestDesc');
    assert.ok(
      manifestDesc.includes('cache/source-inputs/'),
      `${locale} fieldReleaseManifestDesc must mention cache/source-inputs/`,
    );
  }
});

test('foreground command failure fetches operation-status for errorDetail and falls back to RPC error (review #12)', async () => {
  let snapshotResponse = {
    operation: {
      operationId: 'op-fail-1',
      taskId: 'task-fail-1',
      mode: 'build',
      vmName: 'macos-goldengate',
      status: 'error',
      step: 'prepare',
      progress: 25,
      message: 'Preparing KDK',
      cancelable: false,
      error: 'Tahoe 25G342 KDK missing',
      errorDetail: 'expected Kernel_Debug_Kit_26.7.3_build_25G342.dmg in cache',
    },
  };
  let opSeq = 0;

  const host = createMockHost({
    hello: () => ({ locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'build') {
        // Real host bridge rejects with only an error summary (no errorDetail)
        throw new Error('command failed: exit status 1');
      }
      if (command === 'operation-status') {
        assert.equal(args.operationId, `op-fail-${opSeq}`);
        return snapshotResponse;
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const ctrl = panel.createPanelController({
    bridge: host.bridge,
    pollIntervalMs: 0,
    generateOperationId: () => `op-fail-${++opSeq}`,
  });
  await ctrl.init();

  // With saved operation snapshot: pulls structured error and errorDetail
  await ctrl.submit();
  assert.equal(ctrl.getState().operation.status, 'error');
  assert.equal(ctrl.getState().operation.error, 'Tahoe 25G342 KDK missing');
  assert.equal(ctrl.getState().operation.errorDetail, 'expected Kernel_Debug_Kit_26.7.3_build_25G342.dmg in cache');

  // Without saved operation snapshot: falls back to RPC error
  ctrl.clearOperation();
  snapshotResponse = { operation: null };
  await ctrl.submit();
  assert.equal(ctrl.getState().operation.status, 'error');
  assert.equal(ctrl.getState().operation.error, 'command failed: exit status 1');
  assert.equal(ctrl.getState().operation.errorDetail, '');

  ctrl.destroy();
  host.bridge.destroy();
});

test('import mode supports optional IPSW pick/inspect, submits ipswId, and retry-start sends operationId (review #13 & #4)', async () => {
  let importArgs = null;
  let retryArgs = null;
  let ipswPickCount = 0;

  const host = createMockHost({
    hello: () => ({ locale: 'en-US' }),
    'events.subscribe': () => ({ ok: true }),
    'file.pick': ({ pattern }) => {
      if (pattern.includes('vmdk')) return { id: 'grant-disk', name: 'macos27.qcow2' };
      if (pattern.includes('ipsw')) {
        ipswPickCount += 1;
        return ipswPickCount === 1
          ? { id: 'grant-ipsw-bad', name: 'Wrong_Restore.ipsw' }
          : { id: 'grant-ipsw-good', name: 'UniversalMac_27.2.1_26B131_Restore.ipsw' };
      }
      return { id: 'grant-oc', name: 'OpenCore.img' };
    },
    'file.pickDirectory': ({ purpose }) => ({ id: 'grant-efi', name: 'EFI', isDir: true, purpose }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'inspect-ipsw') {
        if (args.ipswId === 'grant-ipsw-bad') {
          return {
            name: 'Wrong_Restore.ipsw',
            sizeBytes: 1000,
            version: '26.1',
            build: '25B100',
            supported: false,
            reason: 'build mismatch',
          };
        }
        return {
          name: 'UniversalMac_27.2.1_26B131_Restore.ipsw',
          sizeBytes: 15000000000,
          version: '27.2.1',
          build: '26B131',
          supported: true,
          reason: '',
        };
      }
      if (command === 'import') {
        importArgs = args;
        return {
          operationId: args.operationId,
          taskId: 'task-imp-ipsw-1',
          ref: { driver_id: 'macos', name: args.name },
          name: args.name,
          dir: 'D:\\VMs\\imported-ipsw',
          diskPath: 'D:\\VMs\\imported-ipsw\\disk.qcow2',
          efiPath: 'D:\\VMs\\imported-ipsw\\EFI',
          startError: 'VM failed first start',
        };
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
    generateOperationId: () => 'op-imp-ipsw-1',
  });
  await ctrl.init();
  ctrl.setMode('import');
  ctrl.getState().name = 'imported-ipsw';
  await ctrl.pickFile('importDiskFile', 'pickDiskTitle', '*.qcow2;*.img;*.vmdk;*.raw');
  await ctrl.pickDirectory('efiDir', 'pickEFITitle', 'efi');

  // Optional IPSW inspection blocks submit when unsupported
  await ctrl.pickFile('ipswFile', 'pickIPSWTitle', '*.ipsw');
  await ctrl.inspectIPSW();
  assert.equal(ctrl.getState().ipswInfo.supported, false);
  assert.equal(panel.validateForm(ctrl.getState()).canSubmit, false);

  // Re-picking a supported IPSW invalidates stale result and enables submit
  await ctrl.pickFile('ipswFile', 'pickIPSWTitle', '*.ipsw');
  assert.equal(ctrl.getState().ipswInfo, null);
  await ctrl.inspectIPSW();
  assert.equal(ctrl.getState().ipswInfo.supported, true);
  assert.equal(panel.validateForm(ctrl.getState()).canSubmit, true);

  await ctrl.submit();
  assert.equal(importArgs.ipswId, 'grant-ipsw-good');
  assert.equal(ctrl.getState().operation.status, 'done');

  await ctrl.retryStart();
  assert.deepEqual(retryArgs, {
    ref: { driver_id: 'macos', name: 'imported-ipsw' },
    operationId: 'op-imp-ipsw-1',
  });
  assert.equal(ctrl.getState().startedVM, true);

  ctrl.destroy();
  host.bridge.destroy();
});
