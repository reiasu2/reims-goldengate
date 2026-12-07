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
            code: err && typeof err.code === 'number' ? err.code : undefined,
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
    dataRoot: 'D:\\Reims\\data',
    runtimeCommit: '3731afd-p4',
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
        name: 'tahoe-donor',
        state: 'stopped',
        sshUser: 'admin',
        macOSVersion: '26.1',
      },
    ],
    lockedVMs: [],
    activeOperation: null,
    sourceInputsDir: 'D:\\Reims\\data\\plugins\\data\\reims.goldengate\\cache\\source-inputs',
    sourceInputsMissing: [],
    sourceInputsError: '',
    sourceInputsMode: 'manual-r44',
    cachedPSPReady: true,
    cachedKDKPresent: true,
    cachedKDKPath: 'D:\\Reims\\data\\plugins\\data\\reims.goldengate\\cache\\Kernel_Debug_Kit_26.7.3_build_25G342.dmg',
  }, overrides);
}

test('static assets obey Reims-Go CSP, CSS safety, and bridgeApi 1.0.0 rules', () => {
  const html = fs.readFileSync(path.join(repoRoot, 'panel', 'index.html'), 'utf8');
  const css = fs.readFileSync(path.join(repoRoot, 'panel', 'styles.css'), 'utf8');
  const js = fs.readFileSync(path.join(repoRoot, 'panel', 'app.js'), 'utf8');

  assert.equal(/https?:\/\//i.test(css), false, 'styles.css must not reference external http(s) URLs');
  assert.equal(/<a\b/i.test(html), false, 'index.html must not contain external <a> links');
  assert.equal(/(?:href|src|action)\s*=\s*["']\s*https?:/i.test(html), false, 'index.html must not contain external http(s) resource attributes');
  assert.equal(/url\s*\(\s*['"]?\s*https?:/i.test(html), false, 'index.html must not contain external CSS url() references');
  const allowedPlainUrls = new Set([panel.PSP_DOWNLOAD_URL]);
  for (const [name, content] of [['index.html', html], ['app.js', js]]) {
    const urls = content.match(/https?:\/\/[^\s"'`<>)]+/gi) || [];
    for (const u of urls) {
      assert.equal(allowedPlainUrls.has(u), true, `${name} contains unexpected URL: ${u}`);
    }
  }
  const netCallRe = new RegExp(
    '\\b(?:'
    + 'fet' + 'ch\\s*\\(|'
    + 'XMLHttp' + 'Request\\b|'
    + 'Web' + 'Socket\\b|'
    + 'Event' + 'Source\\b|'
    + 'navigator\\s*\\.\\s*send' + 'Beacon\\s*\\('
    + ')',
  );
  assert.equal(netCallRe.test(js), false, 'app.js must not make network calls');
  assert.equal(/type\s*=\s*["']submit["']/i.test(html), false, 'index.html must not contain type="submit"');
  const dynamicExecRe = new RegExp('\\b' + 'ev' + 'al\\s*\\(');
  assert.equal(dynamicExecRe.test(js), false, 'app.js must not use dynamic code execution');
  const dynamicFnRe = new RegExp('\\bnew\\s+' + 'Func' + 'tion\\b');
  assert.equal(dynamicFnRe.test(js), false, 'app.js must not construct functions dynamically');

  // Strict bridgeApi 1.0.0: no 1.1.0 file pickers or host task.updated
  assert.equal(/file\.pickDirectory/.test(js), false, 'app.js must not call file.pickDirectory');
  assert.equal(/file\.pick\b/.test(js), false, 'app.js must not call file.pick');
  assert.equal(/task\.updated/.test(js), false, 'app.js must not depend on task.updated');

  assert.equal(/@import\b/i.test(css), false, 'styles.css must not use @import');
  assert.equal(/\burl\s*\(/i.test(css), false, 'styles.css must not use url()');
  assert.equal(/<\/style/i.test(css), false, 'styles.css must not contain </style');
  assert.equal(/\bexpression\s*\(/i.test(css), false, 'styles.css must not use expression()');
  assert.equal(/<link\b[^>]*rel=["']stylesheet["']/i.test(html), false, 'index.html must inline CSS for opaque-origin sandbox CSP');
  const scriptSrcRe = new RegExp('<' + 'script\\b[^>]*\\bsrc=', 'i');
  assert.equal(scriptSrcRe.test(html), false, 'index.html must inline JS for opaque-origin sandbox CSP');
  assert.equal(html.includes('<style id="gg-inline-styles">'), true, 'index.html must contain inlined styles');
  assert.equal(html.includes('<' + 'script id="gg-inline-app">'), true, 'index.html must contain inlined app script');
});

test('bridge handshake strictly uses bridgeApi 1.0.0 methods and handles theme/locale events', async () => {
  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'en-US', dir: 'ltr' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command }) => {
      assert.equal(command, 'status');
      return sampleStatus();
    },
  });

  const ctrl = panel.createPanelController({ bridge: host.bridge, pollIntervalMs: 0 });
  await ctrl.init();

  const methods = host.rpcCalls.map((c) => c.method);
  assert.deepEqual(methods, ['hello', 'events.subscribe', 'command.invoke']);
  assert.equal(methods.includes('file.pickDirectory'), false);
  assert.equal(methods.includes('file.pick'), false);
  assert.deepEqual(host.rpcCalls[1].params, {
    events: ['view.visibilityChanged'],
  });
  assert.deepEqual(host.rpcCalls[2].params, { command: 'status', args: {} });
  assert.equal(ctrl.getState().locale, 'en-US');
  assert.equal(ctrl.getState().donorName, 'tahoe-donor');
  assert.equal(ctrl.getState().cpus, 8);
  assert.equal(ctrl.getState().memGB, 16);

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
    ipswPath: '',
    ipswInfo: null,
    releaseManifestPath: 'D:\\inputs\\release.json',
    releaseSigPath: '',
    allowUnsignedRelease: false,
    diskSizeGiB: 64,
    buildInjectGPU: true,
    diskPath: '',
    openCorePath: '',
    ovmfDir: '',
    efiDir: '',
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

  // Import mode: GPU inject is allowed with openCorePath (and companion OVMF) even without efiDir
  v = panel.validateForm({
    ...importBase,
    diskPath: 'D:\\images\\disk.qcow2',
    openCorePath: 'D:\\images\\OpenCore.img',
    ovmfDir: 'D:\\images\\OVMF',
    importInjectGPU: true,
  });
  assert.equal(v.canSubmit, true);

  // Import mode: GPU inject blocked when prebuiltKextsReady is false
  v = panel.validateForm({
    ...importBase,
    status: sampleStatus({ prebuiltKextsReady: false }),
    diskPath: 'D:\\images\\disk.qcow2',
    openCorePath: 'D:\\images\\OpenCore.img',
    ovmfDir: 'D:\\images\\OVMF',
    importInjectGPU: true,
  });
  assert.equal(v.canSubmit, false);

  v = panel.validateForm({
    ...importBase,
    diskPath: 'D:\\images\\disk.qcow2',
    efiDir: 'D:\\images\\EFI',
    importInjectGPU: true,
  });
  assert.equal(v.canSubmit, true);
});

test('pick-path populates file/dir paths via command.invoke and preserves value when canceled', async () => {
  const pickCalls = [];
  let cancelNext = false;

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'en-US' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'pick-path') {
        pickCalls.push(args);
        if (cancelNext) return { canceled: true };
        if (args.kind === 'dir') {
          return { path: 'D:\\VMs\\custom-target', name: 'custom-target', canceled: false };
        }
        return { path: 'D:\\Firmwares\\Restore.ipsw', name: 'Restore.ipsw', canceled: false };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const ctrl = panel.createPanelController({ bridge: host.bridge, pollIntervalMs: 0 });
  await ctrl.init();

  const pickedDir = await ctrl.pickPath('targetDir', 'dir', 'pickTargetDirTitle');
  assert.equal(pickedDir.path, 'D:\\VMs\\custom-target');
  assert.equal(ctrl.getState().targetDir, 'D:\\VMs\\custom-target');
  assert.deepEqual(pickCalls[0], {
    kind: 'dir',
    title: 'Choose VM Target Directory',
    initialPath: '',
  });

  const pickedFile = await ctrl.pickPath('ipswPath', 'file', 'pickIPSWTitle', panel.FILE_FILTERS.ipsw);
  assert.equal(pickedFile.path, 'D:\\Firmwares\\Restore.ipsw');
  assert.equal(ctrl.getState().ipswPath, 'D:\\Firmwares\\Restore.ipsw');
  assert.deepEqual(pickCalls[1], {
    kind: 'file',
    title: 'Choose macOS 27 IPSW File',
    filter: panel.FILE_FILTERS.ipsw,
    initialPath: '',
  });

  // Cancel preserves previous path and forwards initialPath
  cancelNext = true;
  const canceled = await ctrl.pickPath('targetDir', 'dir', 'pickTargetDirTitle');
  assert.equal(canceled, null);
  assert.equal(ctrl.getState().targetDir, 'D:\\VMs\\custom-target');
  assert.equal(pickCalls[2].initialPath, 'D:\\VMs\\custom-target');

  // Assert zero 1.1.0 picker RPC calls
  for (const call of host.rpcCalls) {
    assert.notEqual(call.method, 'file.pick');
    assert.notEqual(call.method, 'file.pickDirectory');
  }

  ctrl.destroy();
  host.bridge.destroy();
});

test('inspect-ipsw sends ipswPath, blocks unsupported IPSW, and invalidates on re-pick or manual edit', async () => {
  let pickSeq = 0;
  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'pick-path') {
        pickSeq += 1;
        return {
          path: `D:\\IPSW\\Restore-${pickSeq}.ipsw`,
          name: `Restore-${pickSeq}.ipsw`,
          canceled: false,
        };
      }
      if (command === 'inspect-ipsw') {
        assert.deepEqual(args, { ipswPath: 'D:\\IPSW\\Restore-1.ipsw' });
        return {
          name: 'Restore-1.ipsw',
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
  await ctrl.pickPath('ipswPath', 'file', 'pickIPSWTitle', panel.FILE_FILTERS.ipsw);
  await ctrl.inspectIPSW();

  assert.equal(ctrl.getState().ipswInfo.supported, false);
  assert.equal(panel.validateForm(ctrl.getState()).canSubmit, false);

  // Re-picking clears stale inspection result
  await ctrl.pickPath('ipswPath', 'file', 'pickIPSWTitle', panel.FILE_FILTERS.ipsw);
  assert.equal(ctrl.getState().ipswInfo, null);
  assert.equal(panel.validateForm(ctrl.getState()).canSubmit, true);

  // Manual edit also clears inspection result
  ctrl.getState().ipswInfo = { supported: false, reason: 'stale' };
  ctrl.setPath('ipswPath', 'D:\\IPSW\\Manual.ipsw');
  assert.equal(ctrl.getState().ipswInfo, null);

  ctrl.destroy();
  host.bridge.destroy();
});

test('async build returns immediately, polls operation-status to completion, and launches via launch-vm on startError', async () => {
  let buildArgs = null;
  let launchArgs = null;
  let pollStep = 0;

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'pick-path') {
        if (args.title.includes('目标')) {
          return { path: 'D:\\VMs\\target', name: 'target', canceled: false };
        }
        return { path: 'E:\\Work\\gg', name: 'gg', canceled: false };
      }
      if (command === 'build') {
        buildArgs = args;
        return {
          operationId: args.operationId,
          status: 'running',
          operation: {
            operationId: args.operationId,
            mode: 'build',
            vmName: args.name,
            status: 'running',
            step: 'download',
            progress: 5,
            message: 'Queued build',
            cancelable: true,
            error: '',
            errorDetail: '',
            result: null,
          },
        };
      }
      if (command === 'operation-status') {
        assert.deepEqual(args, { operationId: 'op-test-build-1' });
        pollStep += 1;
        if (pollStep === 1) {
          return {
            operation: {
              operationId: 'op-test-build-1',
              mode: 'build',
              vmName: 'macos-goldengate',
              status: 'running',
              step: 'assemble',
              progress: 55,
              message: 'Assembling disk image',
              cancelable: true,
              error: '',
              errorDetail: '',
              result: null,
            },
          };
        }
        return {
          operation: {
            operationId: 'op-test-build-1',
            mode: 'build',
            vmName: 'macos-goldengate',
            status: 'done',
            step: 'complete',
            progress: 100,
            message: 'Completed',
            cancelable: false,
            error: '',
            errorDetail: '',
            result: {
              name: 'macos-goldengate',
              dir: 'D:\\VMs\\target\\macos-goldengate',
              diskPath: 'D:\\VMs\\target\\macos-goldengate\\disk.qcow2',
              openCorePath: 'D:\\VMs\\target\\macos-goldengate\\OpenCore.img',
              efiPath: 'D:\\VMs\\target\\macos-goldengate\\EFI',
              startError: 'WHPX busy',
            },
          },
        };
      }
      if (command === 'launch-vm') {
        launchArgs = args;
        return { ok: true, started: true, name: args.name, error: '' };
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
  await ctrl.pickPath('targetDir', 'dir', 'pickTargetDirTitle');
  await ctrl.pickPath('workDir', 'dir', 'pickWorkDirTitle');
  ctrl.getState().sshUser = 'builder';
  ctrl.getState().startAfter = true;

  // submit() resolves immediately with running operation
  await ctrl.submit();
  assert.deepEqual(buildArgs, {
    operationId: 'op-test-build-1',
    dataRoot: '',
    name: 'macos-goldengate',
    targetDir: 'D:\\VMs\\target',
    donorName: 'tahoe-donor',
    sshUser: 'builder',
    downloadIPSW: false,
    ipswPath: '',
    kdkPath: '',
    releaseManifestPath: '',
    releaseSigPath: '',
    allowUnsignedRelease: false,
    diskSizeGiB: 128,
    workDir: 'E:\\Work\\gg',
    cpus: 8,
    memory: '16G',
    resolution: '1920x1080',
    gpu: 'auto',
    diskController: 'nvme',
    injectReimsGPU: true,
    start: true,
  });
  assert.equal(ctrl.getState().operation.status, 'running');
  assert.equal(ctrl.getState().operation.step, 'download');
  assert.equal(ctrl.getState().operation.progress, 5);

  // First poll advances progress
  await ctrl.pollOperationStatus();
  assert.equal(ctrl.getState().operation.status, 'running');
  assert.equal(ctrl.getState().operation.step, 'assemble');
  assert.equal(ctrl.getState().operation.progress, 55);

  // Second poll completes with startError preserved
  await ctrl.pollOperationStatus();
  assert.equal(ctrl.getState().operation.status, 'done');
  assert.equal(ctrl.getState().operation.result.startError, 'WHPX busy');
  assert.equal(ctrl.getState().startedVM, false);

  // Retry start invokes launch-vm directly
  await ctrl.retryStart();
  assert.deepEqual(launchArgs, { name: 'macos-goldengate' });
  assert.equal(ctrl.getState().startedVM, true);
  assert.equal(ctrl.getState().operation.result.dir, 'D:\\VMs\\target\\macos-goldengate');

  ctrl.destroy();
  host.bridge.destroy();
});

test('async import supports optional IPSW, submits exact path args, polls to done, and launches via launch-vm', async () => {
  let importArgs = null;
  let launchArgs = null;
  let ipswPickCount = 0;

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'en-US' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'pick-path') {
        if (args.kind === 'dir') {
          return args.title.includes('OVMF')
            ? { path: 'D:\\Boot\\OVMF', name: 'OVMF', canceled: false }
            : { path: 'D:\\Boot\\EFI', name: 'EFI', canceled: false };
        }
        if (args.filter && args.filter.includes('vmdk')) {
          return { path: 'D:\\Disks\\macos27.qcow2', name: 'macos27.qcow2', canceled: false };
        }
        if (args.filter && args.filter.includes('ipsw')) {
          ipswPickCount += 1;
          return ipswPickCount === 1
            ? { path: 'D:\\IPSW\\Wrong_Restore.ipsw', name: 'Wrong_Restore.ipsw', canceled: false }
            : { path: 'D:\\IPSW\\UniversalMac_27.2.1_26B131_Restore.ipsw', name: 'UniversalMac_27.2.1_26B131_Restore.ipsw', canceled: false };
        }
        return { path: 'D:\\Boot\\OpenCore.img', name: 'OpenCore.img', canceled: false };
      }
      if (command === 'inspect-ipsw') {
        if (args.ipswPath.includes('Wrong')) {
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
          status: 'running',
          operation: {
            operationId: args.operationId,
            mode: 'import',
            vmName: args.name,
            status: 'running',
            step: 'prepare',
            progress: 10,
            message: 'Importing disk',
            cancelable: true,
            error: '',
            errorDetail: '',
            result: null,
          },
        };
      }
      if (command === 'operation-status') {
        return {
          operation: {
            operationId: args.operationId,
            mode: 'import',
            vmName: 'imported-ipsw',
            status: 'done',
            step: 'complete',
            progress: 100,
            message: 'Done',
            cancelable: false,
            error: '',
            errorDetail: '',
            result: {
              name: 'imported-ipsw',
              dir: 'D:\\VMs\\imported-ipsw',
              diskPath: 'D:\\VMs\\imported-ipsw\\disk.qcow2',
              openCorePath: 'D:\\VMs\\imported-ipsw\\OpenCore.img',
              efiPath: 'D:\\VMs\\imported-ipsw\\EFI',
              startError: '',
            },
          },
        };
      }
      if (command === 'launch-vm') {
        launchArgs = args;
        return { ok: true, started: true, name: args.name, error: '' };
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
  await ctrl.pickPath('diskPath', 'file', 'pickDiskTitle', panel.FILE_FILTERS.disk);
  await ctrl.pickPath('openCorePath', 'file', 'pickOpenCoreTitle', panel.FILE_FILTERS.openCore);
  await ctrl.pickPath('ovmfDir', 'dir', 'pickOVMFTitle');
  await ctrl.pickPath('efiDir', 'dir', 'pickEFITitle');
  ctrl.getState().importInjectGPU = true;

  // Optional IPSW inspection blocks submit when unsupported
  await ctrl.pickPath('ipswPath', 'file', 'pickIPSWTitle', panel.FILE_FILTERS.ipsw);
  await ctrl.inspectIPSW();
  assert.equal(ctrl.getState().ipswInfo.supported, false);
  assert.equal(panel.validateForm(ctrl.getState()).canSubmit, false);

  // Re-picking a supported IPSW invalidates stale result and enables submit
  await ctrl.pickPath('ipswPath', 'file', 'pickIPSWTitle', panel.FILE_FILTERS.ipsw);
  assert.equal(ctrl.getState().ipswInfo, null);
  await ctrl.inspectIPSW();
  assert.equal(ctrl.getState().ipswInfo.supported, true);
  assert.equal(panel.validateForm(ctrl.getState()).canSubmit, true);

  await ctrl.submit();
  assert.deepEqual(importArgs, {
    operationId: 'op-imp-ipsw-1',
    dataRoot: '',
    name: 'imported-ipsw',
    targetDir: '',
    diskPath: 'D:\\Disks\\macos27.qcow2',
    openCorePath: 'D:\\Boot\\OpenCore.img',
    efiDir: 'D:\\Boot\\EFI',
    ovmfDir: 'D:\\Boot\\OVMF',
    ipswPath: 'D:\\IPSW\\UniversalMac_27.2.1_26B131_Restore.ipsw',
    cpus: 8,
    memory: '16G',
    resolution: '1920x1080',
    gpu: 'auto',
    diskController: 'nvme',
    injectReimsGPU: true,
    start: false,
  });
  assert.equal(ctrl.getState().operation.status, 'running');

  await ctrl.pollOperationStatus();
  assert.equal(ctrl.getState().operation.status, 'done');
  assert.equal(ctrl.getState().startedVM, false);

  // Even when startAfter was false and startError is empty, result panel can launch via launch-vm
  await ctrl.retryStart();
  assert.deepEqual(launchArgs, { name: 'imported-ipsw' });
  assert.equal(ctrl.getState().startedVM, true);

  ctrl.destroy();
  host.bridge.destroy();
});

test('cancel invokes cancel command once and transitions to canceled via poll', async () => {
  let cancelCalls = 0;

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'build') {
        return {
          operationId: args.operationId,
          status: 'running',
          operation: {
            operationId: args.operationId,
            mode: 'build',
            vmName: args.name,
            status: 'running',
            step: 'prepare',
            progress: 20,
            message: 'Preparing',
            cancelable: true,
          },
        };
      }
      if (command === 'cancel') {
        cancelCalls += 1;
        assert.deepEqual(args, { operationId: 'op-cancel-1' });
        return { ok: true, operationId: 'op-cancel-1', status: 'canceling' };
      }
      if (command === 'operation-status') {
        return {
          operation: {
            operationId: 'op-cancel-1',
            mode: 'build',
            vmName: 'macos-goldengate',
            status: 'canceled',
            step: 'prepare',
            progress: 20,
            message: 'Canceled by user',
            cancelable: false,
          },
        };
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
  await ctrl.submit();

  // Trigger cancel twice concurrently — second call must be ignored while canceling
  await Promise.all([ctrl.cancel(), ctrl.cancel()]);
  assert.equal(cancelCalls, 1);
  assert.equal(ctrl.getState().canceling, true);

  await ctrl.pollOperationStatus();
  assert.equal(ctrl.getState().operation.status, 'canceled');
  assert.equal(ctrl.getState().canceling, false);

  ctrl.destroy();
  host.bridge.destroy();
});

test('reopening panel restores status.activeOperation automatically and syncs operation-status', async () => {
  let pollCount = 0;
  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') {
        return sampleStatus({
          activeOperation: {
            operationId: 'op-resumed-1',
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
    ipswPath: '',
    ipswInfo: null,
    releaseManifestPath: '',
    releaseSigPath: '',
    allowUnsignedRelease: false,
    diskSizeGiB: 128,
    buildInjectGPU: false,
    diskPath: 'D:\\Disks\\disk.qcow2',
    openCorePath: '',
    ovmfDir: '',
    efiDir: '',
    importInjectGPU: false,
    importTouched: true,
    operation: null,
  };

  // Existing OpenCore image without OVMF and without EFI rebuild must be blocked
  let v = panel.validateForm({
    ...importBase,
    openCorePath: 'D:\\Boot\\OpenCore.img',
  });
  assert.equal(v.ovmfRequired, true);
  assert.equal(v.importOvmfError, 'required');
  assert.equal(v.canSubmit, false);

  // OpenCore + EFI dir without GPU injection still does not rebuild OpenCore, so OVMF is required
  v = panel.validateForm({
    ...importBase,
    openCorePath: 'D:\\Boot\\OpenCore.img',
    efiDir: 'D:\\Boot\\EFI',
    importInjectGPU: false,
  });
  assert.equal(v.ovmfRequired, true);
  assert.equal(v.importOvmfError, 'required');
  assert.equal(v.canSubmit, false);

  // Providing companion OVMF unblocks OpenCore image import
  v = panel.validateForm({
    ...importBase,
    openCorePath: 'D:\\Boot\\OpenCore.img',
    ovmfDir: 'D:\\Boot\\OVMF',
  });
  assert.equal(v.ovmfRequired, true);
  assert.equal(v.importOvmfError, '');
  assert.equal(v.canSubmit, true);

  // OpenCore + EFI dir + GPU injection rebuilds via EFI, so OVMF is not required
  v = panel.validateForm({
    ...importBase,
    openCorePath: 'D:\\Boot\\OpenCore.img',
    efiDir: 'D:\\Boot\\EFI',
    importInjectGPU: true,
  });
  assert.equal(v.ovmfRequired, false);
  assert.equal(v.importOvmfError, '');
  assert.equal(v.canSubmit, true);

  // EFI-only import without OVMF remains allowed
  v = panel.validateForm({
    ...importBase,
    efiDir: 'D:\\Boot\\EFI',
    importInjectGPU: false,
  });
  assert.equal(v.ovmfRequired, false);
  assert.equal(v.importOvmfError, '');
  assert.equal(v.canSubmit, true);
});

test('delayed operation-status poll responses cannot overwrite terminal state or a newer operation (review #8)', async () => {
  const pollResolvers = [];
  let opSeq = 0;

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'build') {
        return {
          operationId: args.operationId,
          status: 'running',
          operation: {
            operationId: args.operationId,
            mode: 'build',
            vmName: args.name,
            status: 'running',
            step: 'download',
            progress: 0,
            message: 'Started',
            cancelable: true,
          },
        };
      }
      if (command === 'operation-status') {
        return new Promise((resolve) => {
          pollResolvers.push({ operationId: args.operationId, resolve });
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

  // Case 1: earlier in-flight poll resolves after a forced poll already reached done
  await ctrl.submit();
  const stalePoll1 = ctrl.pollOperationStatus();
  await new Promise((r) => setTimeout(r, 10));
  const freshPoll1 = ctrl.pollOperationStatus({ force: true });
  await new Promise((r) => setTimeout(r, 10));

  assert.equal(pollResolvers.length, 2);
  pollResolvers[1].resolve({
    operation: {
      operationId: 'op-race-1',
      mode: 'build',
      vmName: 'macos-goldengate',
      status: 'done',
      step: 'complete',
      progress: 100,
      message: 'Done',
      cancelable: false,
      result: { name: 'macos-goldengate', dir: 'D:\\VMs\\macos-goldengate', startError: '' },
    },
  });
  await freshPoll1;
  assert.equal(ctrl.getState().operation.status, 'done');

  // Release delayed running snapshot for op-race-1 — must not regress done -> running
  pollResolvers[0].resolve({
    operation: {
      operationId: 'op-race-1',
      mode: 'build',
      vmName: 'macos-goldengate',
      status: 'running',
      step: 'assemble',
      progress: 55,
      message: 'Stale running snapshot',
      cancelable: true,
    },
  });
  await stalePoll1;
  assert.equal(ctrl.getState().operation.status, 'done');
  assert.equal(ctrl.getState().operation.progress, 100);
  assert.equal(panel.validateForm(ctrl.getState()).isRunning, false);

  // Case 2: delayed poll from op-race-2 resolves after user starts op-race-3
  ctrl.clearOperation();
  await ctrl.submit();
  assert.equal(ctrl.getState().operation.operationId, 'op-race-2');
  const stalePoll2 = ctrl.pollOperationStatus();
  await new Promise((r) => setTimeout(r, 10));
  const staleResolver2 = pollResolvers[2];

  // Finish op-race-2 and start op-race-3
  ctrl.applyActiveOperation({
    operationId: 'op-race-2',
    mode: 'build',
    vmName: 'macos-goldengate',
    status: 'done',
    step: 'complete',
    progress: 100,
    result: { name: 'macos-goldengate', dir: 'D:\\VMs\\macos-goldengate', startError: '' },
  });
  ctrl.clearOperation();
  await ctrl.submit();
  assert.equal(ctrl.getState().operation.operationId, 'op-race-3');

  staleResolver2.resolve({
    operation: {
      operationId: 'op-race-2',
      mode: 'build',
      vmName: 'macos-goldengate',
      status: 'running',
      step: 'assemble',
      progress: 70,
      message: 'Stale from op-race-2',
      cancelable: true,
    },
  });
  await stalePoll2;
  assert.equal(ctrl.getState().operation.operationId, 'op-race-3');
  assert.equal(ctrl.getState().operation.status, 'running');
  assert.equal(ctrl.getState().operation.progress, 0);

  ctrl.destroy();
  host.bridge.destroy();
});

test('KDK, release manifest, and keep-open hints exist in zh-CN and en-US (review #10)', () => {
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
    const keepOpen = panel.translate(locale, 'keepOpenHint');
    assert.ok(keepOpen.length > 10, `${locale} keepOpenHint must be non-empty`);
  }
});

test('foreground command failure fetches operation-status for errorDetail and falls back to RPC error (review #12)', async () => {
  let snapshotResponse = {
    operation: {
      operationId: 'op-fail-1',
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
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'build') {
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

  await ctrl.submit();
  assert.equal(ctrl.getState().operation.status, 'error');
  assert.equal(ctrl.getState().operation.error, 'Tahoe 25G342 KDK missing');
  assert.equal(ctrl.getState().operation.errorDetail, 'expected Kernel_Debug_Kit_26.7.3_build_25G342.dmg in cache');

  ctrl.clearOperation();
  snapshotResponse = { operation: null };
  await ctrl.submit();
  assert.equal(ctrl.getState().operation.status, 'error');
  assert.equal(ctrl.getState().operation.error, 'command failed: exit status 1');
  assert.equal(ctrl.getState().operation.errorDetail, '');

  ctrl.destroy();
  host.bridge.destroy();
});

test('launch-vm safely starts installed lockedVMs and reports errors without overwriting state', async () => {
  const launchCalls = [];
  let failNext = false;

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') {
        return sampleStatus({
          lockedVMs: [
            {
              name: 'macos-goldengate',
              state: 'stopped',
              dir: 'D:\\Reims\\data\\vms\\macos-goldengate',
              build: '26B131',
              kind: 'goldengate-26B131',
            },
            {
              name: 'macos-goldengate-2',
              state: 'stopped',
              dir: 'D:\\Reims\\data\\vms\\macos-goldengate-2',
              build: '26B131',
              kind: 'goldengate-26B131',
            },
          ],
        });
      }
      if (command === 'launch-vm') {
        launchCalls.push(args);
        if (failNext) {
          return { ok: false, started: false, name: args.name, error: 'QMP greeting timeout' };
        }
        return { ok: true, started: true, name: args.name, error: '' };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const ctrl = panel.createPanelController({ bridge: host.bridge, pollIntervalMs: 0 });
  await ctrl.init();
  assert.equal(ctrl.getState().status.lockedVMs.length, 2);

  // Success path updates lockedVM state to running
  await ctrl.launchVM('macos-goldengate');
  assert.deepEqual(launchCalls[0], { name: 'macos-goldengate' });
  assert.equal(ctrl.getState().launchedVMName, 'macos-goldengate');
  assert.equal(ctrl.getState().launchError, '');
  assert.equal(ctrl.getState().status.lockedVMs[0].state, 'running');

  // Failure path records launchError and keeps second VM stopped
  failNext = true;
  await ctrl.launchVM('macos-goldengate-2');
  assert.deepEqual(launchCalls[1], { name: 'macos-goldengate-2' });
  assert.equal(ctrl.getState().launchError, 'QMP greeting timeout');
  assert.equal(ctrl.getState().launchErrorVMName, 'macos-goldengate-2');
  assert.equal(ctrl.getState().status.lockedVMs[1].state, 'stopped');

  ctrl.destroy();
  host.bridge.destroy();
});

test('repair-opencore opens only for stopped VMs, picks paths, submits exact args, refreshes status on success, and keeps panel open on error', async () => {
  const repairCalls = [];
  let statusCalls = 0;
  let failNextRepair = false;

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') {
        statusCalls += 1;
        return sampleStatus({
          lockedVMs: [
            {
              name: 'macos-27-stopped',
              state: 'stopped',
              dir: 'D:\\Reims\\data\\vms\\macos-27-stopped',
              build: '26B131',
              kind: 'goldengate-26B131',
              opencoreTampered: statusCalls === 1,
              backupReady: true,
            },
            {
              name: 'macos-27-running',
              state: 'running',
              dir: 'D:\\Reims\\data\\vms\\macos-27-running',
              build: '26B131',
              kind: 'goldengate-26B131',
              opencoreTampered: false,
              backupReady: true,
            },
          ],
        });
      }
      if (command === 'pick-path') {
        if (args.kind === 'dir') {
          return { path: 'D:\\Boot\\CustomEFI', name: 'CustomEFI', canceled: false };
        }
        return { path: 'D:\\Boot\\opencore-apfs.img', name: 'opencore-apfs.img', canceled: false };
      }
      if (command === 'repair-opencore') {
        repairCalls.push(args);
        if (failNextRepair) {
          return { ok: false, error: 'EFI directory missing OC/OpenCore.efi' };
        }
        return { ok: true, name: args.name };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const ctrl = panel.createPanelController({ bridge: host.bridge, pollIntervalMs: 0 });
  await ctrl.init();
  assert.equal(statusCalls, 1);

  // Running VM cannot open repair panel
  ctrl.openRepair('macos-27-running');
  assert.equal(ctrl.getState().repairOpenVMName, '');

  // Stopped VM toggles repair panel open
  ctrl.toggleRepair('macos-27-stopped');
  assert.equal(ctrl.getState().repairOpenVMName, 'macos-27-stopped');

  // Pick OpenCore image & EFI dir, enable GPU injection
  await ctrl.pickRepairPath('repairOpenCorePath', 'file', 'pickOpenCoreTitle', panel.FILE_FILTERS.openCore);
  await ctrl.pickRepairPath('repairEFIDir', 'dir', 'pickEFITitle');
  ctrl.setRepairField('repairInjectGPU', true);
  assert.equal(ctrl.getState().repairOpenCorePath, 'D:\\Boot\\opencore-apfs.img');
  assert.equal(ctrl.getState().repairEFIDir, 'D:\\Boot\\CustomEFI');
  assert.equal(ctrl.getState().repairInjectGPU, true);

  // Failure path records repairError and keeps repair panel open for retry
  failNextRepair = true;
  await ctrl.repairOpenCore('macos-27-stopped');
  assert.deepEqual(repairCalls[0], {
    name: 'macos-27-stopped',
    openCorePath: 'D:\\Boot\\opencore-apfs.img',
    efiDir: 'D:\\Boot\\CustomEFI',
    injectReimsGPU: true,
  });
  assert.equal(ctrl.getState().repairError, 'EFI directory missing OC/OpenCore.efi');
  assert.equal(ctrl.getState().repairErrorVMName, 'macos-27-stopped');
  assert.equal(ctrl.getState().repairOpenVMName, 'macos-27-stopped');
  assert.equal(statusCalls, 1);

  // Clearing EFI dir preserves repairInjectGPU (works with openCorePath or blank for GPU sync)
  ctrl.setRepairField('repairEFIDir', '');
  assert.equal(ctrl.getState().repairInjectGPU, true);

  // Success path closes repair panel, records repairedVMName, and auto-refreshes status
  failNextRepair = false;
  await ctrl.repairOpenCore('macos-27-stopped');
  assert.deepEqual(repairCalls[1], {
    name: 'macos-27-stopped',
    openCorePath: 'D:\\Boot\\opencore-apfs.img',
    efiDir: '',
    injectReimsGPU: true,
  });
  assert.equal(ctrl.getState().repairError, '');
  assert.equal(ctrl.getState().repairedVMName, 'macos-27-stopped');
  assert.equal(ctrl.getState().repairOpenVMName, '');
  assert.equal(statusCalls, 2);
  assert.equal(ctrl.getState().status.lockedVMs[0].opencoreTampered, false);

  ctrl.destroy();
  host.bridge.destroy();
});

test('launch-vm with restored:true clears opencoreTampered and sets auto-restored feedback', async () => {
  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') {
        return sampleStatus({
          lockedVMs: [
            {
              name: 'macos-tampered',
              state: 'stopped',
              dir: 'D:\\Reims\\data\\vms\\macos-tampered',
              build: '26B131',
              kind: 'goldengate-26B131',
              opencoreTampered: true,
              backupReady: true,
            },
          ],
        });
      }
      if (command === 'launch-vm') {
        return { ok: true, started: true, restored: true, name: args.name, error: '' };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const ctrl = panel.createPanelController({ bridge: host.bridge, pollIntervalMs: 0 });
  await ctrl.init();
  assert.equal(ctrl.getState().status.lockedVMs[0].opencoreTampered, true);

  await ctrl.launchVM('macos-tampered');
  assert.equal(ctrl.getState().launchedVMName, 'macos-tampered');
  assert.equal(ctrl.getState().launchedVMRestored, true);
  assert.equal(ctrl.getState().status.lockedVMs[0].state, 'running');
  assert.equal(ctrl.getState().status.lockedVMs[0].opencoreTampered, false);

  // Verify bilingual restored & tamper/backup labels
  const zhRestored = panel.translate('zh-CN', 'launchRestoredSucceeded', { name: 'macos-tampered' });
  assert.ok(zhRestored.includes('检测到引导镜像曾被覆盖，已自动恢复锁定 OpenCore 并启动虚拟机 macos-tampered'));
  assert.equal(panel.translate('zh-CN', 'vmTampered'), '引导被覆盖 · 启动时自动恢复');
  assert.equal(panel.translate('en-US', 'vmTampered'), 'Boot overwritten · Auto-restores on launch');
  assert.equal(panel.translate('zh-CN', 'vmBackupProtected'), '已受备份保护');
  assert.equal(panel.translate('en-US', 'vmBackupProtected'), 'Backup protected');
  assert.equal(panel.translate('zh-CN', 'vmNoBackup'), '未建备份');
  assert.equal(panel.translate('en-US', 'vmNoBackup'), 'No backup');

  ctrl.destroy();
  host.bridge.destroy();
});

test('panel wording removes legacy authorized-donor text and drops duplicate H1 title', () => {
  const html = fs.readFileSync(path.join(repoRoot, 'panel', 'index.html'), 'utf8');
  const js = fs.readFileSync(path.join(repoRoot, 'panel', 'app.js'), 'utf8');

  assert.equal(html.includes('已授权'), false, 'index.html must not contain legacy 已授权 wording');
  assert.equal(js.includes('已授权'), false, 'app.js must not contain legacy 已授权 wording');
  assert.equal(panel.translate('zh-CN', 'statusDonors'), '可用停机供体');
  assert.equal(panel.translate('zh-CN', 'donorEmptyTitle'), '未找到停机的供体虚拟机');
  assert.equal(panel.translate('en-US', 'donorEmptyTitle'), 'No stopped donor VM found');
  assert.equal(/<h1\b/i.test(html), false, 'index.html must omit duplicate H1 title already rendered by host');
  assert.equal(html.includes('class="gg-kpi-grid"'), true, 'index.html must use HostView-aligned 4-up KPI grid');
  assert.equal(html.includes('class="gg-card-head"'), false, 'index.html must use external section titles instead of boxed card headers');
});

function createMinimalDoc(ids) {
  const byId = new Map();
  function makeNode(tag, id) {
    const attrs = new Map();
    const classes = new Set();
    const children = [];
    const eventListeners = new Map();
    const scrollIntoViewCalls = [];
    const node = {
      tagName: tag.toUpperCase(),
      id: id || '',
      value: '',
      checked: false,
      disabled: false,
      title: '',
      placeholder: '',
      parentElement: null,
      children,
      style: { setProperty() {} },
      dataset: {},
      classList: {
        add(...cs) { for (const c of cs) classes.add(c); },
        remove(...cs) { for (const c of cs) classes.delete(c); },
        toggle(c, force) {
          if (force === undefined) {
            if (classes.has(c)) classes.delete(c);
            else classes.add(c);
          } else if (force) {
            classes.add(c);
          } else {
            classes.delete(c);
          }
        },
        contains(c) { return classes.has(c); },
      },
      set className(val) {
        classes.clear();
        for (const c of String(val || '').split(/\s+/).filter(Boolean)) classes.add(c);
      },
      get className() {
        return Array.from(classes).join(' ');
      },
      _text: '',
      get textContent() { return this._text; },
      set textContent(v) {
        this._text = String(v ?? '');
        if (this._text === '') children.length = 0;
      },
      setAttribute(k, v) { attrs.set(k, String(v)); },
      getAttribute(k) { return attrs.has(k) ? attrs.get(k) : null; },
      hasAttribute(k) { return attrs.has(k); },
      addEventListener(type, fn) {
        if (!eventListeners.has(type)) eventListeners.set(type, new Set());
        eventListeners.get(type).add(fn);
      },
      removeEventListener(type, fn) {
        const set = eventListeners.get(type);
        if (set) set.delete(fn);
      },
      dispatchEvent(ev) {
        const event = typeof ev === 'string'
          ? { type: ev, target: node, defaultPrevented: false, preventDefault() { this.defaultPrevented = true; } }
          : ev;
        if (!event.target) event.target = node;
        if (typeof event.preventDefault !== 'function') {
          event.defaultPrevented = Boolean(event.defaultPrevented);
          event.preventDefault = () => { event.defaultPrevented = true; };
        }
        if (event.type === 'click' && node.disabled) return false;
        const set = eventListeners.get(event.type);
        if (set) {
          for (const fn of set) fn(event);
        }
        return !event.defaultPrevented;
      },
      scrollIntoViewCalls,
      scrollIntoView(opts) {
        scrollIntoViewCalls.push({
          opts,
          wasHidden: classes.has('is-hidden'),
        });
      },
      appendChild(child) {
        child.parentElement = node;
        children.push(child);
        return child;
      },
      querySelector(sel) {
        const all = this.querySelectorAll(sel);
        return all.length > 0 ? all[0] : null;
      },
      querySelectorAll(sel) {
        const m = /^\[([^=\]]+)(?:="([^"]*)")?\]$/.exec(sel);
        const out = [];
        function walk(n) {
          for (const ch of n.children) {
            if (m) {
              const attrName = m[1];
              const attrVal = m[2];
              if (ch.hasAttribute(attrName) && (attrVal === undefined || ch.getAttribute(attrName) === attrVal)) {
                out.push(ch);
              }
            }
            walk(ch);
          }
        }
        walk(this);
        return out;
      },
    };
    return node;
  }
  for (const id of ids) {
    byId.set(id, makeNode('div', id));
  }
  return {
    documentElement: makeNode('html'),
    getElementById(id) { return byId.get(id) || null; },
    createElement(tag) { return makeNode(tag); },
    querySelectorAll() { return []; },
  };
}

test('gpuSyncNeeded badge and 1-click syncGPUDriver invoke repair-opencore with empty paths + injectReimsGPU:true and refresh status', async () => {
  const repairCalls = [];
  let statusCalls = 0;

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') {
        statusCalls += 1;
        return sampleStatus({
          runtimeCommit: '6a1f03f',
          prebuiltKextsReady: true,
          lockedVMs: [
            {
              name: 'macos-27-stale',
              state: 'stopped',
              dir: 'D:\\Reims\\data\\vms\\macos-27-stale',
              build: '26B131',
              kind: 'goldengate-26B131',
              backupReady: true,
              opencoreTampered: false,
              reimsKextsInjected: true,
              runtimeCommit: statusCalls === 1 ? '3731afd' : '6a1f03f',
              gpuSyncNeeded: statusCalls === 1,
            },
          ],
        });
      }
      if (command === 'repair-opencore') {
        repairCalls.push(args);
        return {
          ok: true,
          name: args.name,
          openCorePath: 'D:\\Reims\\data\\vms\\macos-27-stale\\opencore.qcow2',
          backupReady: true,
          sha256: 'abc123',
          reimsKextsInjected: true,
          runtimeCommit: '6a1f03f',
        };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc([
    'locked-vms-card',
    'locked-vms-list',
    'locked-vm-feedback-wrap',
    'locked-vm-feedback',
    'locked-vm-feedback-text',
  ]);
  const ctrl = panel.createPanelController({ bridge: host.bridge, doc, pollIntervalMs: 0 });
  await ctrl.init();

  const list = doc.getElementById('locked-vms-list');
  const badge = list.querySelector('[data-vm-gpusync-badge="macos-27-stale"]');
  assert.ok(badge, 'gpuSyncNeeded badge should render when vm.gpuSyncNeeded && prebuiltKextsReady');
  assert.equal(badge.textContent, '启动时自动同步 GPU 驱动');
  assert.ok(badge.title.length > 0, 'gpuSyncNeeded badge should have explanatory tooltip');
  assert.equal(list.querySelector('[data-sync-gpu="macos-27-stale"]'), null, 'row stays clean without an extra manual sync button because launch-vm auto-syncs');

  // Opening repair drawer disables launch button
  ctrl.openRepair('macos-27-stale');
  assert.equal(list.querySelector('[data-launch-vm="macos-27-stale"]').disabled, true);
  // Repair panel checkbox is enabled even with blank OpenCore & EFI paths
  const repairCheck = list.querySelector('[data-repair-inject-gpu]');
  assert.ok(repairCheck);
  assert.equal(repairCheck.disabled, false);
  ctrl.closeRepair();

  // Execute programmatic syncGPUDriver
  await ctrl.syncGPUDriver('macos-27-stale');
  assert.equal(repairCalls.length, 1);
  assert.deepEqual(repairCalls[0], {
    name: 'macos-27-stale',
    openCorePath: '',
    efiDir: '',
    injectReimsGPU: true,
  });
  assert.equal(statusCalls, 2);
  assert.equal(ctrl.getState().syncedGPUVMName, 'macos-27-stale');
  assert.equal(ctrl.getState().syncedGPUCommit, '6a1f03f');
  assert.equal(ctrl.getState().status.lockedVMs[0].gpuSyncNeeded, false);

  // Badge disappears after refresh; green feedback notice shown
  assert.equal(list.querySelector('[data-vm-gpusync-badge="macos-27-stale"]'), null);
  assert.equal(
    doc.getElementById('locked-vm-feedback-text').textContent,
    '已将虚拟机 macos-27-stale 的 Reims GPU 驱动同步至当前运行时 6a1f03f。',
  );
  assert.equal(
    panel.translate('en-US', 'syncGPUSucceeded', { name: 'macos-27-stale', commit: '6a1f03f' }),
    'Synced Reims GPU kexts for VM macos-27-stale to active runtime 6a1f03f.',
  );

  ctrl.destroy();
  host.bridge.destroy();
});

test('launch-vm with gpuSynced:true updates VM state and renders bilingual feedback (including restored + gpuSynced)', async () => {
  let nextResp = { ok: true, started: true, restored: false, gpuSynced: true, name: 'macos-27-gpu', error: '' };
  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'en-US' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command }) => {
      if (command === 'status') {
        return sampleStatus({
          runtimeCommit: '6a1f03f',
          lockedVMs: [
            {
              name: 'macos-27-gpu',
              state: 'stopped',
              dir: 'D:\\Reims\\data\\vms\\macos-27-gpu',
              build: '26B131',
              kind: 'goldengate-26B131',
              backupReady: true,
              opencoreTampered: false,
              reimsKextsInjected: false,
              runtimeCommit: '',
              gpuSyncNeeded: true,
            },
            {
              name: 'macos-27-both',
              state: 'stopped',
              dir: 'D:\\Reims\\data\\vms\\macos-27-both',
              build: '26B131',
              kind: 'goldengate-26B131',
              backupReady: true,
              opencoreTampered: true,
              reimsKextsInjected: false,
              runtimeCommit: '',
              gpuSyncNeeded: true,
            },
          ],
        });
      }
      if (command === 'launch-vm') {
        return nextResp;
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc([
    'locked-vms-card',
    'locked-vms-list',
    'locked-vm-feedback-wrap',
    'locked-vm-feedback',
    'locked-vm-feedback-text',
  ]);
  const ctrl = panel.createPanelController({ bridge: host.bridge, doc, pollIntervalMs: 0 });
  await ctrl.init();

  await ctrl.launchVM('macos-27-gpu');
  assert.equal(ctrl.getState().launchedVMName, 'macos-27-gpu');
  assert.equal(ctrl.getState().launchedVMGPUSynced, true);
  assert.equal(ctrl.getState().launchedVMRestored, false);
  assert.equal(ctrl.getState().status.lockedVMs[0].gpuSyncNeeded, false);
  assert.equal(ctrl.getState().status.lockedVMs[0].reimsKextsInjected, true);
  assert.equal(ctrl.getState().status.lockedVMs[0].runtimeCommit, '6a1f03f');
  assert.ok(
    doc.getElementById('locked-vm-feedback-text').textContent.includes('Reims GPU kexts'),
    'en-US launch feedback should mention GPU kexts sync',
  );

  nextResp = { ok: true, started: true, restored: true, gpuSynced: true, name: 'macos-27-both', error: '' };
  await ctrl.launchVM('macos-27-both');
  assert.equal(ctrl.getState().launchedVMRestored, true);
  assert.equal(ctrl.getState().launchedVMGPUSynced, true);
  assert.equal(ctrl.getState().status.lockedVMs[1].opencoreTampered, false);
  assert.equal(ctrl.getState().status.lockedVMs[1].gpuSyncNeeded, false);
  assert.ok(
    doc.getElementById('locked-vm-feedback-text').textContent.includes('restored locked OpenCore'),
    'combined feedback should mention restored OpenCore',
  );
  assert.ok(
    doc.getElementById('locked-vm-feedback-text').textContent.includes('synced Reims GPU kexts'),
    'combined feedback should mention synced GPU kexts',
  );

  // Also verify zh-CN translations
  assert.ok(panel.translate('zh-CN', 'launchGPUSyncedSucceeded', { name: 'vm1' }).includes('Reims GPU 驱动'));
  assert.ok(panel.translate('zh-CN', 'launchRestoredAndGPUSyncedSucceeded', { name: 'vm1' }).includes('恢复锁定 OpenCore'));
  assert.ok(panel.translate('zh-CN', 'launchRestoredAndGPUSyncedSucceeded', { name: 'vm1' }).includes('Reims GPU 驱动'));

  ctrl.destroy();
  host.bridge.destroy();
});

test('import mode allows injectReimsGPU:true with openCorePath only (no efiDir)', async () => {
  let importArgs = null;
  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'en-US' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'import') {
        importArgs = args;
        return {
          operationId: args.operationId,
          status: 'running',
          operation: {
            operationId: args.operationId,
            mode: 'import',
            vmName: args.name,
            status: 'running',
            step: 'prepare',
            progress: 10,
            message: 'Importing',
            cancelable: true,
          },
        };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const ctrl = panel.createPanelController({
    bridge: host.bridge,
    pollIntervalMs: 0,
    generateOperationId: () => 'op-import-oc-gpu',
  });
  await ctrl.init();

  ctrl.setMode('import');
  ctrl.getState().name = 'imported-oc-gpu';
  ctrl.setPath('diskPath', 'D:\\Disks\\macos27.qcow2');
  ctrl.setPath('openCorePath', 'D:\\Boot\\OpenCore.img');
  ctrl.setPath('ovmfDir', 'D:\\Boot\\OVMF');
  ctrl.getState().importInjectGPU = true;

  // Clearing efiDir (already empty) keeps importInjectGPU enabled when openCorePath is set
  ctrl.setPath('efiDir', '');
  assert.equal(ctrl.getState().importInjectGPU, true);
  assert.equal(panel.validateForm(ctrl.getState()).canSubmit, true);

  await ctrl.submit();
  assert.equal(importArgs.openCorePath, 'D:\\Boot\\OpenCore.img');
  assert.equal(importArgs.efiDir, '');
  assert.equal(importArgs.injectReimsGPU, true);

  // Clearing openCorePath when efiDir is also empty resets importInjectGPU
  ctrl.clearOperation();
  ctrl.setPath('openCorePath', '');
  assert.equal(ctrl.getState().importInjectGPU, false);

  ctrl.destroy();
  host.bridge.destroy();
});

test('experimental alpha notice, Tahoe tokens, sticky footer, and collapsible hardware summary render properly', async () => {
  const html = fs.readFileSync(path.join(repoRoot, 'panel', 'index.html'), 'utf8');
  const css = fs.readFileSync(path.join(repoRoot, 'panel', 'styles.css'), 'utf8');

  const zhSummary = panel.translate('zh-CN', 'riskSummary', { version: '27.2.1', build: '26B131' });
  const enSummary = panel.translate('en-US', 'riskSummary', { version: '27.2.1', build: '26B131' });
  assert.equal(zhSummary, '实验测试版 · 可用性较低（macOS 27.2.1 / 26B131）— 仅供尝鲜与测试，暂不建议日常使用');
  assert.equal(enSummary, 'Experimental Alpha · Low Usability (macOS 27.2.1 / 26B131) — for testing only; not for daily use');

  for (const locale of ['zh-CN', 'en-US']) {
    const body = panel.translate(locale, 'riskBody', {
      version: '27.2.1',
      build: '26B131',
      donorBuild: '25G342',
      minDisk: 80,
      minFree: 120,
    });
    assert.ok(body.includes('26B131'), `${locale} riskBody must mention pinned build 26B131`);
    assert.ok(body.includes('25G342'), `${locale} riskBody must mention donor build 25G342`);
    assert.ok(body.includes('SF Symbols'), `${locale} riskBody must mention known SF Symbols quirk`);
  }

  assert.ok(css.includes('--fw-regular: 450'), 'styles.css must adopt Reims-Go font weights');
  assert.ok(css.includes('position: sticky;'), 'styles.css must keep bottom footer sticky inside 640px frame');
  assert.equal(/@media\s*\(max-width:\s*640px\)/.test(css), false, 'styles.css must keep 4-up KPI grid and horizontal rows at 630px host width');
  assert.ok(html.includes('id="hardware-details"'), 'index.html must include collapsible hardware disclosure');
  assert.ok(html.includes('id="hardware-summary"'), 'index.html must include live hardware summary');

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command }) => {
      if (command === 'status') return sampleStatus();
      throw new Error(`Unexpected command ${command}`);
    },
  });
  const doc = createMinimalDoc(['risk-summary', 'risk-body', 'hardware-summary']);
  const ctrl = panel.createPanelController({ bridge: host.bridge, doc, pollIntervalMs: 0 });
  await ctrl.init();

  assert.equal(doc.getElementById('risk-summary').textContent, zhSummary);
  assert.equal(doc.getElementById('hardware-summary').textContent, '8 核 · 16 GB · 1920×1080 · GPU 驱动');

  ctrl.destroy();
  host.bridge.destroy();
});

test('collapsible quick start guide (#guide-details) renders bilingual zh-CN and en-US copy including KDK & SSH sub-guides', async () => {
  const html = fs.readFileSync(path.join(repoRoot, 'panel', 'index.html'), 'utf8');
  const css = fs.readFileSync(path.join(repoRoot, 'panel', 'styles.css'), 'utf8');
  assert.ok(html.includes('id="guide-details"'), 'index.html must include #guide-details disclosure');
  assert.ok(html.includes('class="gg-disclosure gg-guide-card"'), '#guide-details must use Tahoe disclosure card classes');
  assert.equal(/<details[^>]*id="guide-details"[^>]*\bopen\b/i.test(html), false, '#guide-details must be collapsed by default');

  assert.ok(html.includes('class="gg-guide-sublist"'), '#guide-details must include .gg-guide-sublist');
  assert.ok(html.includes('id="guide-kdk"'), 'index.html must include #guide-kdk sub-guide');
  assert.ok(html.includes('id="guide-ssh"'), 'index.html must include #guide-ssh sub-guide');
  assert.equal(/<details[^>]*id="guide-kdk"[^>]*\bopen\b/i.test(html), false, '#guide-kdk must be collapsed by default');
  assert.equal(/<details[^>]*id="guide-ssh"[^>]*\bopen\b/i.test(html), false, '#guide-ssh must be collapsed by default');
  assert.equal(/<a\b/i.test(html.slice(html.indexOf('id="guide-details"'), html.indexOf('id="status-loading"'))), false, 'guide must not include external <a> links');

  assert.ok(html.includes('developer.apple.com/download/all/'), '#guide-kdk must mention Apple Developer Downloads path');
  assert.ok(html.includes('Kernel_Debug_Kit_26.7.3_build_25G342.dmg'), '#guide-kdk must include exact KDK filename');
  assert.ok(html.includes('ssh-keygen -t ed25519 -N ""'), '#guide-ssh must include ssh-keygen command');
  assert.ok(html.includes('chmod 700 ~/.ssh &amp;&amp; chmod 600 ~/.ssh/authorized_keys'), '#guide-ssh must include authorized_keys chmod command');
  assert.ok(html.includes('/etc/sudoers.d/goldengate'), '#guide-ssh must include passwordless sudo command');
  assert.ok(html.includes('xcode-select --install'), '#guide-ssh must include xcode-select --install command');
  assert.ok(
    html.includes('xcode-select -p &amp;&amp; xcrun --find clang &amp;&amp; xcrun --find llvm-objdump &amp;&amp; command -v codesign &amp;&amp; git --version'),
    '#guide-ssh must include updated Xcode CLT SSH precheck command without python3.14',
  );
  assert.equal(html.includes('python3.14 --version'), false, '#guide-ssh must not require python3.14 --version');
  assert.equal(html.includes('解除拦截'), false, 'guide must remove outdated source-inputs blocking wording');

  for (const cls of ['.gg-guide-sublist', '.gg-guide-sub', '.gg-guide-sub-summary', '.gg-guide-sub-body', '.gg-guide-code', '.gg-guide-cmd']) {
    assert.ok(css.includes(cls), `styles.css must define ${cls}`);
  }
  assert.ok(css.includes('overflow-x: auto;'), 'styles.css must allow horizontal scrolling on long command snippets');
  assert.ok(css.includes('user-select: text;'), 'styles.css must make code/cmd snippets selectable');

  const guideKeys = [
    'guideTitle',
    'guideSubtitle',
    'guideStep1Title',
    'guideStep1Line1',
    'guideStep1Line2',
    'guideStep1Line3',
    'guideStep1Line4',
    'guideStep2Title',
    'guideStep2BuildLabel',
    'guideStep2BuildDesc',
    'guideStep2ImportLabel',
    'guideStep2ImportDesc',
    'guideStep3Title',
    'guideStep3Line1',
    'guideStep3Line2',
    'guideKdkTitle',
    'guideKdkStep1Pre',
    'guideKdkStep1Post',
    'guideKdkStep2Pre',
    'guideKdkStep2Mid1',
    'guideKdkStep2Mid2',
    'guideKdkStep2Post',
    'guideKdkStep3Pre',
    'guideKdkStep3Post',
    'guideSshTitle',
    'guideSshStep1Lead',
    'guideSshStep1Pre',
    'guideSshStep1Post',
    'guideSshStep2Lead',
    'guideSshStep2Desc',
    'guideSshStep3Lead',
    'guideSshStep3Pre',
    'guideSshPubKeyPath',
    'guideSshStep3Mid',
    'guideSshStep3Post',
    'guideSshStep4Lead',
    'guideSshStep4Pre',
    'guideSshStep5Lead',
    'guideSshStep5Desc',
    'guideSshStep6Lead',
    'guideSshStep6Pre',
    'guideSshStep6Strong',
    'guideSshStep6Post',
    'guideFootnote',
  ];

  for (const key of guideKeys) {
    assert.ok(html.includes(`data-i18n="${key}"`), `index.html must bind data-i18n="${key}"`);
    assert.notEqual(panel.translate('zh-CN', key), key, `zh-CN translation missing for ${key}`);
    assert.notEqual(panel.translate('en-US', key), key, `en-US translation missing for ${key}`);
  }

  assert.equal(panel.translate('zh-CN', 'guideTitle'), '快速上手教程');
  assert.equal(panel.translate('en-US', 'guideTitle'), 'Quick Start Guide');
  assert.equal(panel.translate('zh-CN', 'guideKdkTitle'), 'KDK 获取教程（Kernel_Debug_Kit_26.7.3_build_25G342.dmg）');
  assert.equal(panel.translate('en-US', 'guideKdkTitle'), 'How to get the KDK (Kernel_Debug_Kit_26.7.3_build_25G342.dmg)');
  assert.equal(panel.translate('zh-CN', 'guideSshTitle'), '供体免密 SSH、sudo 与工具链配置教程（仅「从供体构建」需要）');
  assert.equal(panel.translate('en-US', 'guideSshTitle'), 'Donor passwordless SSH, sudo & toolchain setup (Build mode only)');

  const doc = createMinimalDoc([]);
  const i18nNodes = guideKeys.map((key) => {
    const node = doc.createElement('span');
    node.setAttribute('data-i18n', key);
    return node;
  });
  doc.querySelectorAll = (sel) => (sel === '[data-i18n]' ? i18nNodes : []);

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command }) => {
      if (command === 'status') return sampleStatus();
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const ctrl = panel.createPanelController({ bridge: host.bridge, doc, pollIntervalMs: 0 });
  await ctrl.init();
  const byKey = new Map(guideKeys.map((k, idx) => [k, i18nNodes[idx]]));
  assert.equal(byKey.get('guideTitle').textContent, '快速上手教程');
  assert.equal(byKey.get('guideSubtitle').textContent, '3 步完成构建、导入与安全启动');
  assert.equal(byKey.get('guideKdkTitle').textContent, 'KDK 获取教程（Kernel_Debug_Kit_26.7.3_build_25G342.dmg）');
  assert.equal(byKey.get('guideSshTitle').textContent, '供体免密 SSH、sudo 与工具链配置教程（仅「从供体构建」需要）');
  assert.equal(byKey.get('guideSshPubKeyPath').textContent, 'C:\\Users\\<用户名>\\.ssh\\id_ed25519.pub');
  assert.ok(byKey.get('guideStep1Line1').textContent.includes('200+ GB'));
  assert.ok(byKey.get('guideStep1Line2').textContent.includes('xcode-select --install'));
  assert.equal(byKey.get('guideStep1Line2').textContent.includes('Python 3.14'), false);
  assert.ok(byKey.get('guideStep1Line3').textContent.includes('CPython 3.14.10'));
  assert.ok(byKey.get('guideStep1Line4').textContent.includes('一次性隔离快照'));
  assert.ok(byKey.get('guideStep1Line4').textContent.includes('不会改动供体原盘'));
  assert.equal(byKey.get('guideSshStep5Lead').textContent.includes('Python 3.14'), false);
  assert.ok(byKey.get('guideSshStep5Desc').textContent.includes('CPython 3.14.10'));

  host.dispatchFromHost({
    type: 'reims:event',
    event: 'locale.changed',
    data: { locale: 'en-US', dir: 'ltr' },
  });
  assert.equal(byKey.get('guideTitle').textContent, 'Quick Start Guide');
  assert.equal(byKey.get('guideSubtitle').textContent, '3 steps to build, import & launch');
  assert.equal(byKey.get('guideKdkTitle').textContent, 'How to get the KDK (Kernel_Debug_Kit_26.7.3_build_25G342.dmg)');
  assert.equal(byKey.get('guideSshTitle').textContent, 'Donor passwordless SSH, sudo & toolchain setup (Build mode only)');
  assert.equal(byKey.get('guideSshPubKeyPath').textContent, 'C:\\Users\\<user>\\.ssh\\id_ed25519.pub');
  assert.ok(byKey.get('guideStep1Line1').textContent.includes('200+ GB'));
  assert.ok(byKey.get('guideStep1Line2').textContent.includes('xcode-select --install'));
  assert.equal(byKey.get('guideStep1Line2').textContent.includes('Python 3.14'), false);
  assert.ok(byKey.get('guideStep1Line3').textContent.includes('CPython 3.14.10'));
  assert.ok(byKey.get('guideStep1Line4').textContent.includes('isolated snapshot'));
  assert.ok(byKey.get('guideStep1Line4').textContent.includes('never modified'));
  assert.equal(byKey.get('guideSshStep5Lead').textContent.includes('Python 3.14'), false);
  assert.ok(byKey.get('guideSshStep5Desc').textContent.includes('CPython 3.14.10'));
  assert.ok(byKey.get('guideFootnote').textContent.includes('Experimental alpha'));

  ctrl.destroy();
  host.bridge.destroy();
});

test('Phase 2B non-blocking default build, sourceInputsMode states, legacy alpha.3 fallback, I/O error details, and clean mode/locale transitions', async () => {
  const missingFour = [
    'kernel_repair_efi.tar',
    'kernel_repair_binding.tar',
    'intel_commpage_abi.hpp',
    'Universal-Binaries.dmg',
  ];
  let currentStatus = sampleStatus({
    sourceInputsMode: 'on-donor',
    cachedPSPReady: false,
    sourceInputsDir: 'D:\\Reims\\plugins\\data\\reims.goldengate\\cache\\source-inputs',
    sourceInputsMissing: missingFour,
    sourceInputsError: '',
    cachedKDKPresent: false,
    cachedKDKPath: 'D:\\Reims\\plugins\\data\\reims.goldengate\\cache\\Kernel_Debug_Kit_26.7.3_build_25G342.dmg',
  });
  let statusCalls = 0;

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command }) => {
      if (command === 'status') {
        statusCalls += 1;
        return currentStatus;
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc([
    'source-inputs-notice',
    'source-inputs-card',
    'source-inputs-title',
    'source-inputs-body',
    'source-inputs-psp-note',
    'source-inputs-legacy-hint',
    'source-inputs-dir-wrap',
    'source-inputs-dir',
    'source-inputs-dir-missing',
    'source-inputs-error-wrap',
    'source-inputs-error-text',
    'source-inputs-missing-wrap',
    'source-inputs-missing-list',
    'source-inputs-psp-wrap',
    'source-inputs-psp-url',
    'btn-source-inputs-refresh',
    'desc-kdk',
    'kdk-cache-hint',
    'kdk-cache-label',
    'kdk-cache-path',
    'err-kdk',
    'footer-hint',
    'btn-submit',
  ]);
  doc.getElementById('source-inputs-error-wrap').open = false;

  const ctrl = panel.createPanelController({ bridge: host.bridge, doc, pollIntervalMs: 0 });
  await ctrl.init();

  const notice = doc.getElementById('source-inputs-notice');
  const card = doc.getElementById('source-inputs-card');
  const errWrap = doc.getElementById('source-inputs-error-wrap');

  // 1. Default Build mode with on-donor + 4 missing legacy files + no cached KDK:
  //    source-inputs does NOT block; KDK still gates submit.
  let v = panel.validateForm(ctrl.getState());
  assert.equal(v.sourceInputsMode, 'on-donor');
  assert.equal(v.showSourceInputsNotice, true);
  assert.equal(v.sourceInputsBlocked, false);
  assert.equal(v.kdkRequired, true);
  assert.equal(v.canSubmit, false);
  assert.equal(notice.classList.contains('is-hidden'), false);
  assert.equal(card.classList.contains('gg-notice-info'), true);
  assert.equal(card.classList.contains('gg-notice-error'), false);
  assert.equal(card.classList.contains('gg-notice-warn'), false);
  assert.equal(card.classList.contains('gg-notice-ok'), false);
  assert.equal(
    doc.getElementById('source-inputs-body').textContent,
    panel.translate('zh-CN', 'sourceInputsOnDonorBody'),
  );
  assert.ok(doc.getElementById('source-inputs-body').textContent.includes('Xcode Command Line Tools'));
  assert.ok(doc.getElementById('source-inputs-body').textContent.includes('CPython 3.14.10'));
  assert.equal(doc.getElementById('source-inputs-body').textContent.includes('和 Python 3.14'), false);
  assert.equal(doc.getElementById('source-inputs-psp-note').classList.contains('is-hidden'), true);
  assert.equal(doc.getElementById('source-inputs-legacy-hint').classList.contains('is-hidden'), true);
  assert.equal(doc.getElementById('source-inputs-dir').textContent, currentStatus.sourceInputsDir);
  assert.equal(
    doc.getElementById('footer-hint').textContent,
    panel.translate('zh-CN', 'footerKDKRequired', { donorBuild: '25G342' }),
  );
  assert.equal(doc.getElementById('btn-submit').disabled, true);
  assert.equal(doc.getElementById('err-kdk').classList.contains('is-hidden'), false);

  // 2. Pick local KDK -> default Build becomes submittable even with on-donor & missing legacy files!
  ctrl.setPath('kdkPath', 'D:\\KDK\\Kernel_Debug_Kit_26.7.3_build_25G342.dmg');
  v = panel.validateForm(ctrl.getState());
  assert.equal(v.kdkRequired, false);
  assert.equal(v.canSubmit, true);
  assert.equal(doc.getElementById('btn-submit').disabled, false);
  assert.equal(doc.getElementById('footer-hint').textContent, panel.translate('zh-CN', 'footerReadyBuild'));

  // 3. on-donor with cachedPSPReady:true + all 4 legacy filenames unverified (sourceInputsMissing: [])
  //    Must NOT turn green! Shows PSP cache note + unverified legacy hint.
  currentStatus = sampleStatus({
    sourceInputsMode: 'on-donor',
    cachedPSPReady: true,
    sourceInputsMissing: [],
    sourceInputsError: '',
    cachedKDKPresent: true,
  });
  await ctrl.refreshStatus();
  assert.equal(card.classList.contains('gg-notice-info'), true);
  assert.equal(card.classList.contains('gg-notice-ok'), false, 'unverified legacy filenames must never render green');
  assert.equal(doc.getElementById('source-inputs-psp-note').classList.contains('is-hidden'), false);
  assert.equal(doc.getElementById('source-inputs-legacy-hint').classList.contains('is-hidden'), false);
  assert.ok(doc.getElementById('source-inputs-legacy-hint').textContent.includes('发现旧目录文件'));

  // 4. manual-r44 -> green success style
  currentStatus = sampleStatus({
    sourceInputsMode: 'manual-r44',
    cachedPSPReady: true,
    sourceInputsMissing: [],
    sourceInputsError: '',
    cachedKDKPresent: true,
  });
  await ctrl.refreshStatus();
  assert.equal(card.classList.contains('gg-notice-ok'), true);
  assert.equal(card.classList.contains('gg-notice-info'), false);
  assert.equal(card.classList.contains('gg-notice-error'), false);
  assert.ok(doc.getElementById('source-inputs-body').textContent.includes('r44'));
  assert.equal(doc.getElementById('source-inputs-legacy-hint').classList.contains('is-hidden'), true);

  // 5. generated-candidate -> gentle ready style + PSP note
  currentStatus = sampleStatus({
    sourceInputsMode: 'generated-candidate',
    cachedPSPReady: true,
    sourceInputsMissing: missingFour,
    sourceInputsError: '',
    cachedKDKPresent: true,
  });
  await ctrl.refreshStatus();
  assert.equal(card.classList.contains('gg-notice-ok'), true);
  assert.ok(doc.getElementById('source-inputs-body').textContent.includes('核对所选供体身份'));
  assert.equal(doc.getElementById('source-inputs-psp-note').classList.contains('is-hidden'), false);

  // 6. unknown + real directory I/O error -> collapsible details, neutral card (not red), still submittable
  currentStatus = sampleStatus({
    sourceInputsMode: 'unknown',
    cachedPSPReady: false,
    sourceInputsDir: '',
    sourceInputsMissing: [],
    sourceInputsError: 'permission denied reading source-inputs',
    cachedKDKPresent: true,
  });
  await ctrl.refreshStatus();
  v = panel.validateForm(ctrl.getState());
  assert.equal(v.sourceInputsMode, 'unknown');
  assert.equal(v.canSubmit, true, 'sourceInputsError must not block default build submit');
  assert.equal(card.classList.contains('gg-source-notice-neutral'), true);
  assert.equal(card.classList.contains('gg-notice-error'), false);
  assert.equal(card.classList.contains('gg-notice-warn'), false);
  assert.equal(doc.getElementById('source-inputs-dir-wrap').classList.contains('is-hidden'), true);
  assert.equal(doc.getElementById('source-inputs-dir-missing').classList.contains('is-hidden'), false);
  assert.equal(errWrap.classList.contains('is-hidden'), false);
  assert.equal(doc.getElementById('source-inputs-error-text').textContent, 'permission denied reading source-inputs');
  errWrap.open = true;

  // 7. Release Manifest hides source-inputs notice and resets open error details
  ctrl.setPath('releaseManifestPath', 'D:\\Release\\manifest.json');
  ctrl.setPath('releaseSigPath', 'D:\\Release\\manifest.json.sig');
  v = panel.validateForm(ctrl.getState());
  assert.equal(v.showSourceInputsNotice, false);
  assert.equal(v.canSubmit, true);
  assert.equal(notice.classList.contains('is-hidden'), true);
  assert.equal(errWrap.open, false);

  // Clear Release Manifest -> notice returns cleanly
  ctrl.setPath('releaseManifestPath', '');
  assert.equal(notice.classList.contains('is-hidden'), false);

  // 8. Import mode hides notice cleanly with no stale red classes
  ctrl.setMode('import');
  assert.equal(notice.classList.contains('is-hidden'), true);
  assert.equal(card.classList.contains('gg-notice-error'), false);
  ctrl.setMode('build');

  // 9. Legacy alpha.3 status payload omitting sourceInputsMode & cachedPSPReady -> neutral fallback
  const legacyStatus = sampleStatus({
    sourceInputsMissing: missingFour,
    sourceInputsError: '',
    cachedKDKPresent: true,
  });
  delete legacyStatus.sourceInputsMode;
  delete legacyStatus.cachedPSPReady;
  currentStatus = legacyStatus;
  await ctrl.refreshStatus();
  assert.equal(statusCalls, 6);
  v = panel.validateForm(ctrl.getState());
  assert.equal(v.sourceInputsMode, 'legacy');
  assert.equal(v.canSubmit, true);
  assert.equal(card.classList.contains('gg-source-notice-neutral'), true);
  assert.equal(card.classList.contains('gg-notice-ok'), false);
  assert.equal(card.classList.contains('gg-notice-error'), false);
  assert.equal(
    doc.getElementById('source-inputs-body').textContent,
    '当前后端未报告生成能力，旧版可能仍需要手工文件。',
  );
  assert.equal(doc.getElementById('source-inputs-missing-wrap').classList.contains('is-hidden'), false);
  assert.equal(doc.getElementById('source-inputs-missing-list').children.length, 4);
  assert.equal(doc.getElementById('source-inputs-psp-url').textContent, panel.PSP_DOWNLOAD_URL);
  assert.equal(errWrap.classList.contains('is-hidden'), true);

  // 10. Switch locale to en-US -> verify exact en-US copy for legacy and on-donor, zero stale error box
  host.dispatchFromHost({
    type: 'reims:event',
    event: 'locale.changed',
    data: { locale: 'en-US', dir: 'ltr' },
  });
  assert.equal(
    doc.getElementById('source-inputs-body').textContent,
    'The current backend does not report on-donor generation support; older builds may still require manual source-inputs.',
  );

  currentStatus = sampleStatus({
    sourceInputsMode: 'on-donor',
    cachedPSPReady: false,
    sourceInputsMissing: missingFour,
    sourceInputsError: '',
    cachedKDKPresent: true,
  });
  await ctrl.refreshStatus();
  assert.equal(card.classList.contains('gg-notice-info'), true);
  assert.equal(card.classList.contains('gg-notice-error'), false);
  assert.equal(
    doc.getElementById('source-inputs-body').textContent,
    panel.translate('en-US', 'sourceInputsOnDonorBody'),
  );
  assert.ok(doc.getElementById('source-inputs-body').textContent.includes('Xcode Command Line Tools'));
  assert.ok(doc.getElementById('source-inputs-body').textContent.includes('CPython 3.14.10'));
  assert.equal(doc.getElementById('source-inputs-body').textContent.includes('and Python 3.14'), false);
  assert.ok(panel.translate('en-US', 'guideStep2BuildDesc').includes('reims-goldengate.exe'));
  assert.ok(panel.translate('zh-CN', 'guideStep2BuildDesc').includes('reims-goldengate.exe'));

  ctrl.destroy();
  host.bridge.destroy();
});

test('polling handles GG_OPERATION_NOT_FOUND and -32004 with exact ID guard, while retrying transient errors and null', async () => {
  let pollMode = 'transient';
  let opSeq = 0;

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'en-US' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'build') {
        return {
          operationId: args.operationId,
          status: 'running',
          operation: {
            operationId: args.operationId,
            mode: 'build',
            vmName: args.name,
            status: 'running',
            step: 'assemble',
            progress: 42,
            message: 'Assembling',
            cancelable: true,
          },
        };
      }
      if (command === 'operation-status') {
        if (pollMode === 'transient') {
          throw new Error('RPC timeout: host did not respond');
        }
        if (pollMode === 'generic-not-found') {
          throw new Error('file not found');
        }
        if (pollMode === 'wrong-id') {
          throw new Error('GG_OPERATION_NOT_FOUND: operation "op-other" not found');
        }
        if (pollMode === 'legacy-null') {
          return { operation: null };
        }
        if (pollMode === 'exact-marker') {
          throw new Error(`plugin command failed: GG_OPERATION_NOT_FOUND: operation "${args.operationId}" not found`);
        }
        if (pollMode === 'structured-code') {
          const err = new Error('operation missing');
          err.code = -32004;
          throw err;
        }
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc([
    'panel-progress',
    'panel-interrupted',
    'interrupted-title',
    'interrupted-message',
    'interrupted-meta',
    'interrupted-detail-wrap',
    'interrupted-detail',
    'btn-cancel-op',
    'btn-submit',
  ]);
  const ctrl = panel.createPanelController({
    bridge: host.bridge,
    doc,
    pollIntervalMs: 0,
    generateOperationId: () => `op-nf-${++opSeq}`,
  });
  await ctrl.init();
  await ctrl.submit();
  assert.equal(ctrl.getState().operation.operationId, 'op-nf-1');

  // Transient, generic not-found, wrong-id, and legacy null all keep operation running
  for (const mode of ['transient', 'generic-not-found', 'wrong-id', 'legacy-null']) {
    pollMode = mode;
    await ctrl.pollOperationStatus();
    assert.equal(ctrl.getState().operation.status, 'running', `pollMode=${mode} must keep running`);
    assert.equal(panel.validateForm(ctrl.getState()).isRunning, true);
  }

  // Exact marker + matching operationId transitions to interrupted and unlocks form
  pollMode = 'exact-marker';
  await ctrl.pollOperationStatus();
  assert.equal(ctrl.getState().operation.status, 'interrupted');
  assert.equal(ctrl.getState().operation.operationId, 'op-nf-1');
  assert.equal(ctrl.getState().operation.step, 'assemble');
  assert.equal(ctrl.getState().operation.progress, 42);
  assert.equal(ctrl.getState().canceling, false);
  assert.equal(panel.validateForm(ctrl.getState()).isRunning, false);
  assert.equal(doc.getElementById('panel-interrupted').classList.contains('is-hidden'), false);
  assert.ok(doc.getElementById('interrupted-message').textContent.includes('op-nf-1'));
  assert.ok(doc.getElementById('interrupted-message').textContent.includes('reims-goldengate.exe'));
  assert.ok(doc.getElementById('interrupted-meta').textContent.includes('op-nf-1'));

  // Structured -32004 error also transitions to interrupted
  ctrl.clearOperation();
  await ctrl.submit();
  assert.equal(ctrl.getState().operation.operationId, 'op-nf-2');
  pollMode = 'structured-code';
  await ctrl.pollOperationStatus();
  assert.equal(ctrl.getState().operation.status, 'interrupted');
  assert.equal(ctrl.getState().operation.operationId, 'op-nf-2');

  ctrl.destroy();
  host.bridge.destroy();
});

test('unaccepted optimistic op skips visibility polling, canceling locks & disables cancel, and stale catch/running cannot overwrite terminal', async () => {
  let resolveBuild = null;
  const pollDeferred = [];
  let opSeq = 0;

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'build') {
        if (opSeq === 1) {
          return new Promise((resolve) => {
            resolveBuild = () => resolve({
              operationId: args.operationId,
              status: 'running',
              operation: {
                operationId: args.operationId,
                mode: 'build',
                vmName: args.name,
                status: 'running',
                step: 'prepare',
                progress: 15,
                message: 'Preparing',
                cancelable: true,
              },
            });
          });
        }
        return {
          operationId: args.operationId,
          status: 'running',
          operation: {
            operationId: args.operationId,
            mode: 'build',
            vmName: args.name,
            status: 'running',
            step: 'download',
            progress: 5,
            message: 'Started',
            cancelable: true,
          },
        };
      }
      if (command === 'cancel') {
        return { ok: true, operationId: args.operationId, status: 'canceling' };
      }
      if (command === 'operation-status') {
        return new Promise((resolve, reject) => {
          pollDeferred.push({ operationId: args.operationId, resolve, reject });
        });
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc(['panel-progress', 'panel-interrupted', 'btn-cancel-op', 'footer-hint']);
  const ctrl = panel.createPanelController({
    bridge: host.bridge,
    doc,
    pollIntervalMs: 0,
    generateOperationId: () => `op-guard-${++opSeq}`,
  });
  await ctrl.init();

  // 1. Start build (unaccepted yet) and emit view.visibilityChanged -> must NOT poll
  const submitPromise = ctrl.submit();
  await new Promise((r) => setTimeout(r, 10));
  assert.equal(ctrl.getState().operation.accepted, false);
  host.dispatchFromHost({
    type: 'reims:event',
    event: 'view.visibilityChanged',
    data: { visible: true },
  });
  await new Promise((r) => setTimeout(r, 10));
  assert.equal(pollDeferred.length, 0, 'unaccepted optimistic operation must not trigger explicit-ID poll on visibility');

  // Resolve build -> now accepted, visibility event triggers poll
  resolveBuild();
  await submitPromise;
  assert.equal(ctrl.getState().operation.accepted, true);

  // 2. Canceling status keeps polling & form locked, and disables Cancel button
  await ctrl.cancel();
  assert.equal(ctrl.getState().operation.status, 'canceling');
  assert.equal(panel.validateForm(ctrl.getState()).isRunning, true);
  assert.equal(doc.getElementById('btn-cancel-op').disabled, true);
  assert.equal(doc.getElementById('footer-hint').textContent, panel.translate('zh-CN', 'footerCanceling'));

  // Poll while canceling is still allowed
  const stalePoll = ctrl.pollOperationStatus();
  await new Promise((r) => setTimeout(r, 10));
  assert.equal(pollDeferred.length, 1);

  // Transition op-guard-1 to interrupted; delayed running snapshot must NOT overwrite interrupted
  ctrl.applyActiveOperation({
    operationId: 'op-guard-1',
    mode: 'build',
    vmName: 'macos-goldengate',
    status: 'interrupted',
    step: 'prepare',
    progress: 15,
    message: 'Host closed sidecar',
    cancelable: false,
  });
  assert.equal(ctrl.getState().operation.status, 'interrupted');
  ctrl.applyActiveOperation({
    operationId: 'op-guard-1',
    mode: 'build',
    vmName: 'macos-goldengate',
    status: 'running',
    step: 'assemble',
    progress: 50,
    message: 'Late running snapshot',
    cancelable: true,
  });
  assert.equal(ctrl.getState().operation.status, 'interrupted');

  // Start op-guard-2; delayed GG_OPERATION_NOT_FOUND catch from op-guard-1 must be ignored
  ctrl.clearOperation();
  await ctrl.submit();
  assert.equal(ctrl.getState().operation.operationId, 'op-guard-2');
  pollDeferred[0].reject(new Error('GG_OPERATION_NOT_FOUND: operation "op-guard-1" not found'));
  await stalePoll;
  assert.equal(ctrl.getState().operation.operationId, 'op-guard-2');
  assert.equal(ctrl.getState().operation.status, 'running');

  ctrl.destroy();
  host.bridge.destroy();
});

test('5-step progress stepper transitions across download/prepare/assemble/upload/complete and on-donor allows submit even with sourceInputsError', async () => {
  assert.equal(panel.resolveSourceInputsMode({ sourceInputsMode: 'manual-r44' }), 'manual-r44');
  assert.equal(panel.resolveSourceInputsMode({ sourceInputsMode: 'generated-candidate' }), 'generated-candidate');
  assert.equal(panel.resolveSourceInputsMode({ sourceInputsMode: 'on-donor' }), 'on-donor');
  assert.equal(panel.resolveSourceInputsMode({ sourceInputsMode: 'unknown' }), 'unknown');
  assert.equal(panel.resolveSourceInputsMode({ sourceInputsMode: 'future-mode' }), 'unknown');
  assert.equal(panel.resolveSourceInputsMode({}), 'legacy');
  assert.equal(panel.resolveSourceInputsMode(null), 'legacy');

  const steps = [
    { step: 'download', progress: 12, message: 'Downloading PatcherSupportPkg 2.0.5' },
    { step: 'prepare', progress: 38, message: 'Linking bootstrap BootKC on donor' },
    { step: 'assemble', progress: 65, message: 'Binding final BootKernelExtensions.kc' },
    { step: 'upload', progress: 88, message: 'Uploading verified EFI & repair cache' },
  ];
  let pollIdx = 0;

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'en-US' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') {
        return sampleStatus({
          sourceInputsMode: 'on-donor',
          cachedPSPReady: false,
          sourceInputsMissing: [
            'kernel_repair_efi.tar',
            'kernel_repair_binding.tar',
            'intel_commpage_abi.hpp',
            'Universal-Binaries.dmg',
          ],
          sourceInputsError: 'transient stat error on cache/source-inputs',
          cachedKDKPresent: true,
        });
      }
      if (command === 'build') {
        return {
          operationId: args.operationId,
          status: 'running',
          operation: {
            operationId: args.operationId,
            mode: 'build',
            vmName: args.name,
            status: 'running',
            step: steps[0].step,
            progress: steps[0].progress,
            message: steps[0].message,
            cancelable: true,
          },
        };
      }
      if (command === 'operation-status') {
        pollIdx += 1;
        if (pollIdx < steps.length) {
          const cur = steps[pollIdx];
          return {
            operation: {
              operationId: args.operationId,
              mode: 'build',
              vmName: 'macos-goldengate',
              status: 'running',
              step: cur.step,
              progress: cur.progress,
              message: cur.message,
              cancelable: pollIdx < 3,
            },
          };
        }
        return {
          operation: {
            operationId: args.operationId,
            mode: 'build',
            vmName: 'macos-goldengate',
            status: 'done',
            step: 'complete',
            progress: 100,
            message: 'VM registered',
            cancelable: false,
            result: {
              name: 'macos-goldengate',
              dir: 'D:\\VMs\\macos-goldengate',
              startError: '',
            },
          },
        };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc([
    'source-inputs-notice',
    'source-inputs-card',
    'source-inputs-error-wrap',
    'source-inputs-error-text',
    'panel-progress',
    'op-title',
    'op-message',
    'op-percent',
    'op-progress-fill',
    'op-stepper',
    'panel-result',
    'result-title',
    'btn-submit',
  ]);
  const stepper = doc.getElementById('op-stepper');
  const stepNodes = panel.STEP_ORDER.map((stepName) => {
    const li = doc.createElement('li');
    li.className = 'gg-step';
    li.setAttribute('data-step', stepName);
    stepper.appendChild(li);
    return li;
  });
  stepper.querySelectorAll = (sel) => (sel === '.gg-step' ? stepNodes : []);

  const ctrl = panel.createPanelController({
    bridge: host.bridge,
    doc,
    pollIntervalMs: 0,
    generateOperationId: () => 'op-5step-1',
  });
  await ctrl.init();

  // Even with on-donor + missing 4 files + sourceInputsError, build is submittable and card stays info (not red)
  assert.equal(panel.validateForm(ctrl.getState()).canSubmit, true);
  assert.equal(doc.getElementById('source-inputs-card').classList.contains('gg-notice-info'), true);
  assert.equal(doc.getElementById('source-inputs-card').classList.contains('gg-notice-error'), false);
  assert.equal(doc.getElementById('source-inputs-error-wrap').classList.contains('is-hidden'), false);

  await ctrl.submit();
  assert.equal(stepNodes[0].classList.contains('is-active'), true);
  assert.equal(doc.getElementById('op-percent').textContent, '12%');

  await ctrl.pollOperationStatus();
  assert.equal(stepNodes[0].classList.contains('is-done'), true);
  assert.equal(stepNodes[1].classList.contains('is-active'), true);
  assert.equal(doc.getElementById('op-percent').textContent, '38%');

  await ctrl.pollOperationStatus();
  assert.equal(stepNodes[1].classList.contains('is-done'), true);
  assert.equal(stepNodes[2].classList.contains('is-active'), true);
  assert.equal(doc.getElementById('op-percent').textContent, '65%');

  await ctrl.pollOperationStatus();
  assert.equal(stepNodes[2].classList.contains('is-done'), true);
  assert.equal(stepNodes[3].classList.contains('is-active'), true);
  assert.equal(doc.getElementById('op-percent').textContent, '88%');

  await ctrl.pollOperationStatus();
  assert.equal(ctrl.getState().operation.status, 'done');
  assert.equal(ctrl.getState().operation.step, 'complete');
  assert.equal(ctrl.getState().operation.progress, 100);
  assert.equal(doc.getElementById('panel-result').classList.contains('is-hidden'), false);

  ctrl.destroy();
  host.bridge.destroy();
});

test('Build mode optional sshKeyPath input (#build-ssh-key-path) picks file, preserves on cancel, trims on submit, and disables while running', async () => {
  const html = fs.readFileSync(path.join(repoRoot, 'panel', 'index.html'), 'utf8');
  const buildSectionStart = html.indexOf('id="section-build"');
  const importSectionStart = html.indexOf('id="section-import"');
  assert.ok(buildSectionStart > 0 && importSectionStart > buildSectionStart);
  const buildSectionHtml = html.slice(buildSectionStart, importSectionStart);
  assert.ok(buildSectionHtml.includes('id="build-ssh-key-path"'), '#build-ssh-key-path must live inside #section-build');
  assert.ok(buildSectionHtml.includes('id="btn-pick-ssh-key"'), '#btn-pick-ssh-key must live inside #section-build');
  assert.ok(buildSectionHtml.includes('C:\\Users\\&lt;user&gt;\\.ssh\\id_ed25519') || buildSectionHtml.includes('C:\\Users\\<user>\\.ssh\\id_ed25519'), '#build-ssh-key-path must show example placeholder');
  assert.ok(buildSectionHtml.includes('data-i18n="fieldSSHKeyPath"'));
  assert.ok(buildSectionHtml.includes('data-i18n="fieldSSHKeyPathDesc"'));

  const pickCalls = [];
  const buildPayloads = [];
  let cancelNextPick = false;
  let opSeq = 0;

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'pick-path') {
        pickCalls.push(args);
        if (cancelNextPick) return { canceled: true };
        return {
          path: 'C:\\Users\\alice\\.ssh\\id_ed25519',
          name: 'id_ed25519',
          canceled: false,
        };
      }
      if (command === 'build') {
        buildPayloads.push(args);
        return {
          operationId: args.operationId,
          status: 'running',
          operation: {
            operationId: args.operationId,
            mode: 'build',
            vmName: args.name,
            status: 'running',
            step: 'prepare',
            progress: 10,
            message: 'Running',
            cancelable: true,
          },
        };
      }
      if (command === 'operation-status') {
        return {
          operation: {
            operationId: args.operationId,
            mode: 'build',
            vmName: 'macos-goldengate',
            status: 'done',
            step: 'complete',
            progress: 100,
            message: 'Done',
            cancelable: false,
            result: { name: 'macos-goldengate', dir: 'D:\\VMs\\macos-goldengate', startError: '' },
          },
        };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc([
    'section-build',
    'section-import',
    'build-ssh-key-path',
    'btn-pick-ssh-key',
    'btn-clear-ssh-key',
    'btn-submit',
  ]);
  const ctrl = panel.createPanelController({
    bridge: host.bridge,
    doc,
    pollIntervalMs: 0,
    generateOperationId: () => `op-ssh-key-${++opSeq}`,
  });
  await ctrl.init();

  const keyInput = doc.getElementById('build-ssh-key-path');
  const pickBtn = doc.getElementById('btn-pick-ssh-key');
  const clearBtn = doc.getElementById('btn-clear-ssh-key');

  assert.equal(keyInput.placeholder, 'C:\\Users\\<user>\\.ssh\\id_ed25519');
  assert.equal(keyInput.disabled, false);
  assert.equal(pickBtn.disabled, false);
  assert.equal(clearBtn.classList.contains('is-hidden'), true);
  assert.equal(doc.getElementById('section-build').classList.contains('is-hidden'), false);

  // Import mode hides #section-build (so sshKeyPath control is Build-only)
  ctrl.setMode('import');
  assert.equal(doc.getElementById('section-build').classList.contains('is-hidden'), true);
  ctrl.setMode('build');
  assert.equal(doc.getElementById('section-build').classList.contains('is-hidden'), false);

  // Whitespace-only sshKeyPath does not block submit and omits sshKeyPath from payload
  ctrl.setPath('sshKeyPath', '   \t  ');
  assert.equal(panel.validateForm(ctrl.getState()).canSubmit, true);
  await ctrl.submit();
  assert.equal(buildPayloads.length, 1);
  assert.equal(Object.prototype.hasOwnProperty.call(buildPayloads[0], 'sshKeyPath'), false);

  // While running, input & buttons must be disabled
  assert.equal(keyInput.disabled, true);
  assert.equal(pickBtn.disabled, true);
  assert.equal(clearBtn.disabled, true);

  // Finish first operation so we can edit & pick again
  await ctrl.pollOperationStatus();
  ctrl.clearOperation();
  assert.equal(keyInput.disabled, false);
  assert.equal(pickBtn.disabled, false);

  // Pick file via #btn-pick-ssh-key -> invokes pick-path { kind: 'file' } and populates input
  await ctrl.pickPath('sshKeyPath', 'file', 'pickSSHKeyTitle');
  assert.equal(pickCalls.length, 1);
  assert.deepEqual(pickCalls[0], {
    kind: 'file',
    title: panel.translate('zh-CN', 'pickSSHKeyTitle'),
    initialPath: '',
  });
  assert.equal(ctrl.getState().sshKeyPath, 'C:\\Users\\alice\\.ssh\\id_ed25519');
  assert.equal(keyInput.value, 'C:\\Users\\alice\\.ssh\\id_ed25519');
  assert.equal(clearBtn.classList.contains('is-hidden'), false);

  // Canceling pick-path preserves existing value
  cancelNextPick = true;
  const canceled = await ctrl.pickPath('sshKeyPath', 'file', 'pickSSHKeyTitle');
  assert.equal(canceled, null);
  assert.equal(ctrl.getState().sshKeyPath, 'C:\\Users\\alice\\.ssh\\id_ed25519');
  assert.equal(keyInput.value, 'C:\\Users\\alice\\.ssh\\id_ed25519');
  assert.equal(pickCalls[1].initialPath, 'C:\\Users\\alice\\.ssh\\id_ed25519');

  // Non-empty sshKeyPath with surrounding whitespace is trimmed and sent in build payload
  ctrl.setPath('sshKeyPath', '  C:\\Users\\alice\\.ssh\\my key\\id_ed25519  ');
  await ctrl.submit();
  assert.equal(buildPayloads.length, 2);
  assert.equal(buildPayloads[1].sshKeyPath, 'C:\\Users\\alice\\.ssh\\my key\\id_ed25519');
  assert.equal(keyInput.disabled, true);
  assert.equal(pickBtn.disabled, true);

  ctrl.destroy();
  host.bridge.destroy();
});

test('panel/index.html HTML markup contains no type="submit" and every <button> explicitly sets type="button"', () => {
  const rawHtml = fs.readFileSync(path.join(repoRoot, 'panel', 'index.html'), 'utf8');
  const styleBlockRe = new RegExp('<style\\b[^>]*>[\\s\\S]*?<\\/style>', 'gi');
  const scriptBlockRe = new RegExp('<' + 'script\\b[^>]*>[\\s\\S]*?<' + '\\/script>', 'gi');
  const markupOnly = rawHtml.replace(styleBlockRe, '').replace(scriptBlockRe, '');

  assert.equal(/\btype\s*=\s*["']?submit["']?/i.test(markupOnly), false, 'HTML markup must not contain type="submit" (blocked by sandbox="allow-scripts" without allow-forms)');

  const buttonTags = markupOnly.match(/<button\b[^>]*>/gi) || [];
  assert.ok(buttonTags.length > 0, 'HTML markup must contain button elements');
  for (const tag of buttonTags) {
    assert.equal(
      /\btype\s*=\s*["']button["']/i.test(tag),
      true,
      `Every <button> must explicitly specify type="button": ${tag}`,
    );
  }

  const submitTag = buttonTags.find((tag) => /\bid\s*=\s*["']btn-submit["']/i.test(tag));
  assert.ok(submitTag, 'HTML markup must contain #btn-submit button');
  assert.equal(/\btype\s*=\s*["']button["']/i.test(submitTag), true, '#btn-submit must have type="button"');
});

test('clicking #btn-submit triggers build & import without native form submit, prevents duplicate submit, scrolls progress/error/interrupted into view, and syncs #footer-hint error state', async () => {
  async function flushMicrotasks(turns = 12) {
    for (let i = 0; i < turns; i += 1) {
      await Promise.resolve();
    }
  }

  const invoked = [];
  let failBuildError = null;
  let pollMode = 'done';
  let opSeq = 0;

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'build') {
        invoked.push({ command, args });
        if (failBuildError) {
          throw failBuildError;
        }
        return {
          operationId: args.operationId,
          status: 'running',
          operation: {
            operationId: args.operationId,
            mode: 'build',
            vmName: args.name,
            status: 'running',
            step: 'download',
            progress: 5,
            message: 'Starting build',
            cancelable: true,
          },
        };
      }
      if (command === 'import') {
        invoked.push({ command, args });
        return {
          operationId: args.operationId,
          status: 'running',
          operation: {
            operationId: args.operationId,
            mode: 'import',
            vmName: args.name,
            status: 'running',
            step: 'prepare',
            progress: 10,
            message: 'Starting import',
            cancelable: true,
          },
        };
      }
      if (command === 'operation-status') {
        if (pollMode === 'not-found') {
          const err = new Error(`GG_OPERATION_NOT_FOUND: operation "${args.operationId}" not found`);
          err.code = -32004;
          throw err;
        }
        if (pollMode === 'interrupted') {
          return {
            operation: {
              operationId: args.operationId,
              mode: 'build',
              vmName: 'macos-goldengate',
              status: 'interrupted',
              step: 'assemble',
              progress: 40,
              message: 'Sidecar process exited unexpectedly',
              error: 'Sidecar exited',
              cancelable: false,
            },
          };
        }
        return {
          operation: {
            operationId: args.operationId,
            mode: 'build',
            vmName: 'macos-goldengate',
            status: 'done',
            step: 'complete',
            progress: 100,
            message: 'Done',
            cancelable: false,
            result: {
              name: 'macos-goldengate',
              dir: 'D:\\VMs\\macos-goldengate',
              startError: '',
            },
          },
        };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc([
    'gg-form',
    'btn-submit',
    'btn-submit-label',
    'footer-hint',
    'panel-progress',
    'panel-error',
    'error-summary',
    'error-detail-wrap',
    'error-detail',
    'btn-error-back',
    'panel-interrupted',
    'interrupted-title',
    'interrupted-message',
    'interrupted-meta',
    'interrupted-detail-wrap',
    'interrupted-detail',
    'btn-interrupted-back',
    'panel-result',
    'result-title',
  ]);

  const ctrl = panel.createPanelController({
    bridge: host.bridge,
    doc,
    pollIntervalMs: 0,
    generateOperationId: () => `op-click-${++opSeq}`,
  });
  await ctrl.init();

  const submitBtn = doc.getElementById('btn-submit');
  const formEl = doc.getElementById('gg-form');
  const progressPanel = doc.getElementById('panel-progress');
  const errorPanel = doc.getElementById('panel-error');
  const interruptedPanel = doc.getElementById('panel-interrupted');
  const footerHint = doc.getElementById('footer-hint');
  const errBackBtn = doc.getElementById('btn-error-back');
  const interruptedBackBtn = doc.getElementById('btn-interrupted-back');

  assert.equal(submitBtn.disabled, false);
  assert.equal(footerHint.classList.contains('is-error'), false);

  // 1. Trigger Build via #btn-submit click (not ctrl.submit())
  submitBtn.dispatchEvent('click');
  await flushMicrotasks();

  assert.equal(invoked.length, 1);
  assert.equal(invoked[0].command, 'build');
  assert.equal(ctrl.getState().operation.status, 'running');
  assert.equal(progressPanel.classList.contains('is-hidden'), false);
  assert.equal(progressPanel.scrollIntoViewCalls.length, 1);
  assert.equal(progressPanel.scrollIntoViewCalls[0].wasHidden, false, '#panel-progress must be visible before scrollIntoView');
  assert.equal(submitBtn.disabled, true);

  // Attempting duplicate click or form submit while running must NOT re-invoke command
  submitBtn.disabled = false;
  submitBtn.dispatchEvent('click');
  const submitEvent = { type: 'submit', defaultPrevented: false, preventDefault() { this.defaultPrevented = true; } };
  formEl.dispatchEvent(submitEvent);
  await flushMicrotasks();
  assert.equal(submitEvent.defaultPrevented, true);
  assert.equal(invoked.length, 1, 'must not submit duplicate build while running');

  // Complete first build and switch to Import mode
  await ctrl.pollOperationStatus();
  ctrl.clearOperation();

  // 2. Trigger Import via #btn-submit click
  ctrl.setMode('import');
  ctrl.setPath('diskPath', 'D:\\Disks\\macos27.qcow2');
  ctrl.setPath('efiDir', 'D:\\Boot\\EFI');
  assert.equal(submitBtn.disabled, false);

  submitBtn.dispatchEvent('click');
  await flushMicrotasks();

  assert.equal(invoked.length, 2);
  assert.equal(invoked[1].command, 'import');
  assert.equal(invoked[1].args.diskPath, 'D:\\Disks\\macos27.qcow2');
  assert.equal(invoked[1].args.efiDir, 'D:\\Boot\\EFI');
  assert.equal(progressPanel.scrollIntoViewCalls.length, 2);
  assert.equal(progressPanel.scrollIntoViewCalls[1].wasHidden, false);

  await ctrl.pollOperationStatus();
  ctrl.clearOperation();

  // 3. Fast-fail Build via #btn-submit click -> #panel-error scrolls once & #footer-hint shows error state
  ctrl.setMode('build');
  pollMode = 'not-found';
  failBuildError = new Error('SSH precheck failed: permission denied');
  submitBtn.dispatchEvent('click');
  await flushMicrotasks();

  assert.equal(invoked.length, 3);
  assert.equal(ctrl.getState().operation.status, 'error');
  assert.equal(errorPanel.classList.contains('is-hidden'), false);
  assert.equal(errorPanel.scrollIntoViewCalls.length, 1);
  assert.equal(errorPanel.scrollIntoViewCalls[0].wasHidden, false, '#panel-error must be visible before scrollIntoView');
  assert.equal(footerHint.classList.contains('is-error'), true);
  assert.ok(footerHint.textContent.includes('SSH precheck failed: permission denied'));

  // Subsequent unrelated renders (e.g. locale change) must NOT steal scroll again, and en-US copy stays in error state
  host.dispatchFromHost({
    type: 'reims:event',
    event: 'locale.changed',
    data: { locale: 'en-US', dir: 'ltr' },
  });
  ctrl.render();
  assert.equal(errorPanel.scrollIntoViewCalls.length, 1, 'unrelated render() must not re-scroll #panel-error');
  assert.equal(footerHint.classList.contains('is-error'), true);
  assert.ok(footerHint.textContent.includes('Failed (see details above):'));
  assert.ok(footerHint.textContent.includes('SSH precheck failed: permission denied'));

  // Closing error banner restores normal ready state in #footer-hint
  errBackBtn.dispatchEvent('click');
  assert.equal(errorPanel.classList.contains('is-hidden'), true);
  assert.equal(footerHint.classList.contains('is-error'), false);
  assert.equal(footerHint.textContent, panel.translate('en-US', 'footerReadyBuild'));

  // 4. Polling transition from running -> interrupted scrolls #panel-interrupted once & shows error state in #footer-hint
  failBuildError = null;
  pollMode = 'interrupted';
  submitBtn.dispatchEvent('click');
  await flushMicrotasks();
  assert.equal(ctrl.getState().operation.status, 'running');
  assert.equal(interruptedPanel.scrollIntoViewCalls.length, 0);

  await ctrl.pollOperationStatus();
  assert.equal(ctrl.getState().operation.status, 'interrupted');
  assert.equal(interruptedPanel.classList.contains('is-hidden'), false);
  assert.equal(interruptedPanel.scrollIntoViewCalls.length, 1);
  assert.equal(interruptedPanel.scrollIntoViewCalls[0].wasHidden, false);
  assert.equal(footerHint.classList.contains('is-error'), true);
  assert.ok(footerHint.textContent.includes('Interrupted (see details above):'));

  // Unrelated render must not re-scroll #panel-interrupted
  ctrl.render();
  assert.equal(interruptedPanel.scrollIntoViewCalls.length, 1);

  // Dismissing interrupted banner restores ready state
  interruptedBackBtn.dispatchEvent('click');
  assert.equal(interruptedPanel.classList.contains('is-hidden'), true);
  assert.equal(footerHint.classList.contains('is-error'), false);
  assert.equal(footerHint.textContent, panel.translate('en-US', 'footerReadyBuild'));

  ctrl.destroy();
  host.bridge.destroy();
});

test('footer hint prioritizes statusLoading, unsupported, kdkRequired, and !canSubmit over error/interrupted banners, and formats long multiline summaries with leading guidance', async () => {
  async function flushMicrotasks(turns = 12) {
    for (let i = 0; i < turns; i += 1) {
      await Promise.resolve();
    }
  }

  let statusHandler = () => sampleStatus({ cachedKDKPresent: false, cachedKDKPath: '' });
  let failBuildError = null;
  let pollMode = 'not-found';
  let opSeq = 0;

  const multilineLongError =
    'SSH precheck failed on C:\\Users\\Administrator\\Documents\\Reims\\cache\\source-inputs\\macos-27\\very-long-nested-directory\\ssh_key:\r\n'
    + '  Permission denied (publickey,keyboard-interactive)\n\tstderr: connection closed by remote host';
  const expectedCollapsedError =
    'SSH precheck failed on C:\\Users\\Administrator\\Documents\\Reims\\cache\\source-inputs\\macos-27\\very-long-nested-directory\\ssh_key: '
    + 'Permission denied (publickey,keyboard-interactive) stderr: connection closed by remote host';

  const multilineInterruptedError =
    'Sidecar exited unexpectedly\n  code=137\r\n  path=D:\\Reims\\data\\plugins\\data\\reims.goldengate\\work\\long-step-output.log';
  const expectedCollapsedInterrupted =
    'Sidecar exited unexpectedly code=137 path=D:\\Reims\\data\\plugins\\data\\reims.goldengate\\work\\long-step-output.log';

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return statusHandler();
      if (command === 'build') {
        if (failBuildError) throw failBuildError;
        return {
          operationId: args.operationId,
          status: 'running',
          operation: {
            operationId: args.operationId,
            mode: 'build',
            vmName: args.name,
            status: 'running',
            step: 'download',
            progress: 5,
            message: 'Starting build',
            cancelable: true,
          },
        };
      }
      if (command === 'operation-status') {
        if (pollMode === 'interrupted') {
          return {
            operation: {
              operationId: args.operationId,
              mode: 'build',
              vmName: 'macos-goldengate',
              status: 'interrupted',
              step: 'assemble',
              progress: 40,
              message: 'Sidecar process exited unexpectedly',
              error: multilineInterruptedError,
              cancelable: false,
            },
          };
        }
        const err = new Error(`GG_OPERATION_NOT_FOUND: operation "${args.operationId}" not found`);
        err.code = -32004;
        throw err;
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc([
    'gg-form',
    'input-name',
    'btn-submit',
    'btn-submit-label',
    'footer-hint',
    'panel-progress',
    'panel-error',
    'error-summary',
    'error-detail-wrap',
    'error-detail',
    'btn-error-back',
    'panel-interrupted',
    'interrupted-title',
    'interrupted-message',
    'interrupted-meta',
    'interrupted-detail-wrap',
    'interrupted-detail',
    'btn-interrupted-back',
  ]);

  const ctrl = panel.createPanelController({
    bridge: host.bridge,
    doc,
    pollIntervalMs: 0,
    generateOperationId: () => `op-prio-${++opSeq}`,
  });
  await ctrl.init();

  const submitBtn = doc.getElementById('btn-submit');
  const nameInput = doc.getElementById('input-name');
  const footerHint = doc.getElementById('footer-hint');
  const errorPanel = doc.getElementById('panel-error');
  const errBackBtn = doc.getElementById('btn-error-back');
  const interruptedPanel = doc.getElementById('panel-interrupted');
  const interruptedBackBtn = doc.getElementById('btn-interrupted-back');

  // Initially no cached KDK -> blocked with footerKDKRequired
  assert.equal(submitBtn.disabled, true);
  assert.equal(footerHint.classList.contains('is-error'), false);
  assert.equal(footerHint.textContent, panel.translate('zh-CN', 'footerKDKRequired', { donorBuild: '25G342' }));

  // Provide local KDK -> ready to submit
  ctrl.setPath('kdkPath', 'D:\\Downloads\\KDK_25G342.dmg');
  assert.equal(submitBtn.disabled, false);

  // 1. Trigger fast-fail build with long multiline error
  failBuildError = new Error(multilineLongError);
  submitBtn.dispatchEvent('click');
  await flushMicrotasks();

  assert.equal(errorPanel.classList.contains('is-hidden'), false);
  assert.equal(submitBtn.disabled, false);
  assert.equal(footerHint.classList.contains('is-error'), true);
  assert.equal(
    footerHint.textContent,
    `操作失败（请查看上方详情）：${expectedCollapsedError}`,
  );
  assert.equal(footerHint.textContent.startsWith('操作失败（请查看上方详情）：'), true);
  assert.equal(/[\r\n]/.test(footerHint.textContent), false);
  assert.equal(footerHint.title, footerHint.textContent);

  // Verify en-US prefix and collapsed single-line formatting
  host.dispatchFromHost({
    type: 'reims:event',
    event: 'locale.changed',
    data: { locale: 'en-US', dir: 'ltr' },
  });
  ctrl.render();
  assert.equal(footerHint.classList.contains('is-error'), true);
  assert.equal(
    footerHint.textContent,
    `Failed (see details above): ${expectedCollapsedError}`,
  );
  assert.equal(footerHint.textContent.startsWith('Failed (see details above): '), true);
  assert.equal(/[\r\n]/.test(footerHint.textContent), false);

  // Switch back to zh-CN for blocking checks
  host.dispatchFromHost({
    type: 'reims:event',
    event: 'locale.changed',
    data: { locale: 'zh-CN', dir: 'ltr' },
  });
  ctrl.render();

  // 2. While error banner is visible, clearing local KDK must disable submit and show KDK required hint (no .is-error)
  ctrl.setPath('kdkPath', '');
  assert.equal(errorPanel.classList.contains('is-hidden'), false);
  assert.equal(submitBtn.disabled, true);
  assert.equal(footerHint.classList.contains('is-error'), false);
  assert.equal(footerHint.textContent, panel.translate('zh-CN', 'footerKDKRequired', { donorBuild: '25G342' }));
  assert.equal(footerHint.title, '');

  // Restoring local KDK brings back error state in #footer-hint
  ctrl.setPath('kdkPath', 'D:\\Downloads\\KDK_25G342.dmg');
  assert.equal(submitBtn.disabled, false);
  assert.equal(footerHint.classList.contains('is-error'), true);
  assert.equal(footerHint.textContent.startsWith('操作失败（请查看上方详情）：'), true);

  // 3. While error banner is visible, clearing VM name (!v.canSubmit) must disable submit and show footerBlocked (no .is-error)
  const originalName = ctrl.getState().name;
  assert.ok(originalName, 'default VM name must be non-empty');
  nameInput.value = '';
  nameInput.dispatchEvent('input');
  assert.equal(submitBtn.disabled, true);
  assert.equal(footerHint.classList.contains('is-error'), false);
  assert.equal(footerHint.textContent, panel.translate('zh-CN', 'footerBlocked'));

  // Restoring VM name brings back error state in #footer-hint
  nameInput.value = originalName;
  nameInput.dispatchEvent('input');
  assert.equal(submitBtn.disabled, false);
  assert.equal(footerHint.classList.contains('is-error'), true);
  assert.equal(footerHint.textContent.startsWith('操作失败（请查看上方详情）：'), true);

  // 4. While error banner is visible, refreshing status (statusLoading) and unsupported runtime (!supported) take precedence
  let resolveStatus;
  statusHandler = () => new Promise((resolve) => { resolveStatus = resolve; });
  const refreshPromise = ctrl.refreshStatus();
  await flushMicrotasks(2);
  assert.equal(ctrl.getState().statusLoading, true);
  assert.equal(footerHint.classList.contains('is-error'), false);
  assert.equal(footerHint.textContent, panel.translate('zh-CN', 'statusLoading'));

  resolveStatus(sampleStatus({
    supported: false,
    reason: 'WHPX unavailable',
    cachedKDKPresent: false,
    cachedKDKPath: '',
  }));
  await refreshPromise;
  assert.equal(submitBtn.disabled, true);
  assert.equal(footerHint.classList.contains('is-error'), false);
  assert.equal(footerHint.textContent, panel.translate('zh-CN', 'footerUnsupported'));

  // Recover runtime to supported -> error banner still visible, form still valid -> error hint returns
  statusHandler = () => sampleStatus({ cachedKDKPresent: false, cachedKDKPath: '' });
  await ctrl.refreshStatus();
  assert.equal(submitBtn.disabled, false);
  assert.equal(footerHint.classList.contains('is-error'), true);
  assert.equal(footerHint.textContent.startsWith('操作失败（请查看上方详情）：'), true);

  // Closing error banner restores normal ready state
  errBackBtn.dispatchEvent('click');
  assert.equal(errorPanel.classList.contains('is-hidden'), true);
  assert.equal(footerHint.classList.contains('is-error'), false);
  assert.equal(footerHint.textContent, panel.translate('zh-CN', 'footerReadyBuild'));

  // 5. Interrupted banner: verify multiline formatting (zh-CN & en-US) and blocking priority
  failBuildError = null;
  pollMode = 'interrupted';
  submitBtn.dispatchEvent('click');
  await flushMicrotasks();
  await ctrl.pollOperationStatus();

  assert.equal(interruptedPanel.classList.contains('is-hidden'), false);
  assert.equal(footerHint.classList.contains('is-error'), true);
  assert.equal(
    footerHint.textContent,
    `任务已中断（请查看上方说明）：${expectedCollapsedInterrupted}`,
  );
  assert.equal(footerHint.textContent.startsWith('任务已中断（请查看上方说明）：'), true);
  assert.equal(/[\r\n]/.test(footerHint.textContent), false);

  // en-US interrupted prefix
  host.dispatchFromHost({
    type: 'reims:event',
    event: 'locale.changed',
    data: { locale: 'en-US', dir: 'ltr' },
  });
  ctrl.render();
  assert.equal(
    footerHint.textContent,
    `Interrupted (see details above): ${expectedCollapsedInterrupted}`,
  );
  assert.equal(footerHint.textContent.startsWith('Interrupted (see details above): '), true);
  assert.equal(/[\r\n]/.test(footerHint.textContent), false);

  // Clearing local KDK while interrupted banner is visible shows KDK required (no .is-error)
  ctrl.setPath('kdkPath', '');
  assert.equal(submitBtn.disabled, true);
  assert.equal(footerHint.classList.contains('is-error'), false);
  assert.equal(footerHint.textContent, panel.translate('en-US', 'footerKDKRequired', { donorBuild: '25G342' }));

  // Restoring local KDK restores interrupted error hint
  ctrl.setPath('kdkPath', 'D:\\Downloads\\KDK_25G342.dmg');
  assert.equal(submitBtn.disabled, false);
  assert.equal(footerHint.classList.contains('is-error'), true);
  assert.equal(footerHint.textContent.startsWith('Interrupted (see details above): '), true);

  // Dismissing interrupted banner restores ready state
  interruptedBackBtn.dispatchEvent('click');
  assert.equal(interruptedPanel.classList.contains('is-hidden'), true);
  assert.equal(footerHint.classList.contains('is-error'), false);
  assert.equal(footerHint.textContent, panel.translate('en-US', 'footerReadyBuild'));

  ctrl.destroy();
  host.bridge.destroy();
});

test('alpha.6: diskController selector defaults to nvme, supports virtio/ahci in build & import, and disables while running', async () => {
  const submitted = [];
  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'build' || command === 'import') {
        submitted.push({ command, args });
        return {
          operationId: args.operationId,
          status: 'running',
          operation: {
            operationId: args.operationId,
            mode: command,
            vmName: args.name,
            status: 'running',
            step: 'prepare',
            progress: 10,
            message: 'Working',
            cancelable: true,
          },
        };
      }
      if (command === 'operation-status') {
        return {
          operation: {
            operationId: args.operationId,
            mode: submitted[submitted.length - 1].command,
            vmName: 'macos-goldengate',
            status: 'done',
            step: 'complete',
            progress: 100,
            result: { name: 'macos-goldengate', dir: 'D:\\VMs\\macos-goldengate', diskController: submitted[submitted.length - 1].args.diskController },
          },
        };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc([
    'select-disk-controller',
    'desc-disk-controller',
    'select-resolution',
    'desc-resolution',
  ]);
  const ctrl = panel.createPanelController({ bridge: host.bridge, doc, pollIntervalMs: 0, generateOperationId: () => 'op-ctrl-1' });
  await ctrl.init();

  const ctrlSelect = doc.getElementById('select-disk-controller');
  assert.equal(ctrl.getState().diskController, 'nvme');
  assert.equal(ctrlSelect.value, 'nvme');
  assert.equal(ctrlSelect.children.length, 3);
  assert.ok(ctrlSelect.children[0].textContent.includes('NVMe'));

  // Change to virtio via DOM event
  ctrlSelect.value = 'virtio';
  ctrlSelect.dispatchEvent('change');
  assert.equal(ctrl.getState().diskController, 'virtio');

  await ctrl.submit();
  assert.equal(submitted[0].command, 'build');
  assert.equal(submitted[0].args.diskController, 'virtio');
  assert.equal(ctrlSelect.disabled, true, 'disk controller selector must disable while running');

  // Complete and test import mode with ahci + en-US labels
  await ctrl.pollOperationStatus();
  ctrl.clearOperation();
  host.dispatchFromHost({ type: 'reims:event', event: 'locale.changed', data: { locale: 'en-US', dir: 'ltr' } });
  ctrl.setMode('import');
  ctrl.setPath('diskPath', 'D:\\Disks\\m27.qcow2');
  ctrl.setPath('efiDir', 'D:\\Boot\\EFI');
  ctrl.setDiskController('ahci');
  assert.equal(ctrlSelect.value, 'ahci');
  assert.ok(ctrlSelect.children[2].textContent.includes('Compatibility fallback'));

  await ctrl.submit();
  assert.equal(submitted[1].command, 'import');
  assert.equal(submitted[1].args.diskController, 'ahci');

  ctrl.destroy();
  host.bridge.destroy();
});

test('alpha.6: availableRAMGB caps conservative memory/CPU recommendation and high-res triggers Liquid Glass warning', async () => {
  assert.equal(panel.recommendedMemoryGB({ totalRAMGB: 32 }), 16);
  assert.equal(panel.recommendedMemoryGB({ totalRAMGB: 32, availableRAMGB: 14 }), 7);
  assert.equal(panel.recommendedMemoryGB({ totalRAMGB: 32, availableRAMGB: 16 }), 8);
  assert.equal(panel.recommendedMemoryGB({ totalRAMGB: 32, availableRAMGB: 6 }), 4);
  assert.equal(panel.recommendedCPUs({ logicalCPUs: 16, availableRAMGB: 8 }), 4);
  assert.equal(panel.recommendedCPUs({ logicalCPUs: 16, availableRAMGB: 20 }), 8);

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command }) => {
      if (command === 'status') {
        return sampleStatus({
          host: {
            os: 'windows',
            arch: 'amd64',
            logicalCPUs: 16,
            totalRAMGB: 32,
            availableRAMGB: 16.4,
            gpus: [],
          },
        });
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc(['desc-mem', 'select-resolution', 'desc-resolution']);
  const ctrl = panel.createPanelController({ bridge: host.bridge, doc, pollIntervalMs: 0 });
  await ctrl.init();

  assert.equal(ctrl.getState().memGB, 9);
  const descMem = doc.getElementById('desc-mem');
  assert.ok(descMem.textContent.includes('32'), 'must show total RAM');
  assert.ok(descMem.textContent.includes('16.4'), 'must show available RAM');

  const resSelect = doc.getElementById('select-resolution');
  const descRes = doc.getElementById('desc-resolution');
  assert.equal(descRes.classList.contains('gg-warn-text'), false);
  assert.ok(resSelect.children.some((o) => o.value === '1440x900' && o.textContent.includes('低负载')));
  assert.ok(resSelect.children.some((o) => o.value === '1920x1080' && o.textContent.includes('推荐')));

  resSelect.value = '3840x2160';
  resSelect.dispatchEvent('change');
  assert.equal(descRes.classList.contains('gg-warn-text'), true, '4K resolution must highlight warning');

  host.dispatchFromHost({ type: 'reims:event', event: 'locale.changed', data: { locale: 'en-US', dir: 'ltr' } });
  assert.ok(descMem.textContent.includes('16.4 GB available'));
  assert.ok(resSelect.children.some((o) => o.value === '1440x900' && o.textContent.includes('Low-load')));

  ctrl.destroy();
  host.bridge.destroy();
});

test('alpha.6: locked VM card shows hardware badges and switches disk controller only when stopped', async () => {
  const ctrlCalls = [];
  let vmState = 'stopped';
  let vmCtrl = 'ahci';
  let failSwitch = false;

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') {
        return sampleStatus({
          lockedVMs: [
            {
              name: 'macos27-alpha5',
              dir: 'D:\\VMs\\macos27-alpha5',
              state: vmState,
              build: '26B131',
              backupReady: true,
              diskController: vmCtrl,
              cpus: 8,
              memory: '16G',
              resolution: '1920x1080',
              graphics: 'reims-vgpu',
            },
          ],
        });
      }
      if (command === 'set-vm-disk-controller') {
        ctrlCalls.push(args);
        if (failSwitch) throw new Error('reims-ctl failed: flag unsupported');
        const prev = vmCtrl;
        vmCtrl = args.diskController;
        return { ok: true, name: args.name, diskController: vmCtrl, previousDiskController: prev };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc(['locked-vms-card', 'locked-vms-list', 'locked-vm-feedback-wrap', 'locked-vm-feedback', 'locked-vm-feedback-text']);
  const ctrl = panel.createPanelController({ bridge: host.bridge, doc, pollIntervalMs: 0 });
  await ctrl.init();

  const list = doc.getElementById('locked-vms-list');
  const ctrlBadge = list.querySelector('[data-vm-controller-badge="macos27-alpha5"]');
  assert.ok(ctrlBadge, 'controller badge must render');
  assert.equal(ctrlBadge.textContent, 'AHCI');

  const ctrlSelect = list.querySelector('[data-vm-ctrl-select="macos27-alpha5"]');
  const applyBtn = list.querySelector('[data-vm-ctrl-apply="macos27-alpha5"]');
  assert.ok(ctrlSelect && applyBtn);
  assert.equal(applyBtn.disabled, true, 'apply button disabled when draft matches current controller');

  // Switch draft to nvme -> apply enabled
  ctrl.setVMDiskControllerDraft('macos27-alpha5', 'nvme');
  const applyBtn2 = list.querySelector('[data-vm-ctrl-apply="macos27-alpha5"]');
  assert.equal(applyBtn2.disabled, false);

  await ctrl.setVMDiskController('macos27-alpha5', 'nvme');
  assert.deepEqual(ctrlCalls[0], { name: 'macos27-alpha5', diskController: 'nvme', dataRoot: '' });
  assert.equal(list.querySelector('[data-vm-controller-badge="macos27-alpha5"]').textContent, 'NVMe');
  assert.ok(doc.getElementById('locked-vm-feedback-text').textContent.includes('NVMe'));

  // Error handling
  failSwitch = true;
  await ctrl.setVMDiskController('macos27-alpha5', 'virtio');
  assert.equal(doc.getElementById('locked-vm-feedback').classList.contains('gg-notice-error'), true);
  assert.ok(doc.getElementById('locked-vm-feedback-text').textContent.includes('flag unsupported'));

  // Running VM hides controller switcher and blocks RPC
  failSwitch = false;
  vmState = 'running';
  await ctrl.refreshStatus();
  assert.equal(list.querySelector('[data-vm-ctrl-bar="macos27-alpha5"]'), null);
  const resWhileRunning = await ctrl.setVMDiskController('macos27-alpha5', 'virtio');
  assert.equal(resWhileRunning, null);
  assert.equal(ctrlCalls.length, 2);

  ctrl.destroy();
  host.bridge.destroy();
});

test('alpha.6 R1 #5: suspended VM or canChangeDiskController=false disables controller switch with bilingual hint and blocks RPC', async () => {
  const ctrlCalls = [];
  let lockedVMsPayload = [
    {
      name: 'vm-suspended',
      dir: 'D:\\VMs\\vm-suspended',
      state: 'stopped',
      suspended: true,
      diskController: 'nvme',
    },
    {
      name: 'vm-pid-locked',
      dir: 'D:\\VMs\\vm-pid-locked',
      state: 'stopped',
      suspended: false,
      canChangeDiskController: false,
      diskController: 'ahci',
    },
  ];

  assert.equal(panel.canChangeVMDiskController({ state: 'stopped' }), true);
  assert.equal(panel.canChangeVMDiskController({ state: 'stopped', suspended: true }), false);
  assert.equal(panel.canChangeVMDiskController({ state: 'stopped', suspended: false, canChangeDiskController: false }), false);
  assert.equal(panel.canChangeVMDiskController({ state: 'stopped', suspended: true, canChangeDiskController: false }), false);
  assert.equal(panel.canChangeVMDiskController({ state: 'running', canChangeDiskController: false }), false);

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus({ lockedVMs: lockedVMsPayload });
      if (command === 'set-vm-disk-controller') {
        ctrlCalls.push(args);
        return { ok: true, name: args.name, diskController: args.diskController };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc(['locked-vms-card', 'locked-vms-list']);
  const ctrl = panel.createPanelController({ bridge: host.bridge, doc, pollIntervalMs: 0 });
  await ctrl.init();

  const list = doc.getElementById('locked-vms-list');
  // Suspended VM (legacy fallback: canChangeDiskController undefined, suspended: true)
  assert.ok(list.querySelector('[data-vm-suspended-badge="vm-suspended"]'));
  assert.equal(list.querySelector('[data-vm-ctrl-select="vm-suspended"]').disabled, true);
  assert.equal(list.querySelector('[data-vm-ctrl-apply="vm-suspended"]').disabled, true);
  assert.ok(list.querySelector('[data-vm-ctrl-hint="vm-suspended"]').textContent.includes('挂起'));

  // Stopped VM with canChangeDiskController: false (e.g. PID attached)
  assert.equal(list.querySelector('[data-vm-suspended-badge="vm-pid-locked"]'), null);
  assert.equal(list.querySelector('[data-vm-ctrl-select="vm-pid-locked"]').disabled, true);
  assert.equal(list.querySelector('[data-vm-ctrl-apply="vm-pid-locked"]').disabled, true);
  assert.ok(list.querySelector('[data-vm-ctrl-hint="vm-pid-locked"]').textContent.includes('不可切换'));

  // Direct controller calls are blocked without firing RPC
  assert.equal(await ctrl.setVMDiskController('vm-suspended', 'virtio'), null);
  assert.equal(await ctrl.setVMDiskController('vm-pid-locked', 'nvme'), null);
  assert.equal(ctrlCalls.length, 0);

  // Bilingual en-US hint check
  host.dispatchFromHost({ type: 'reims:event', event: 'locale.changed', data: { locale: 'en-US', dir: 'ltr' } });
  assert.ok(list.querySelector('[data-vm-ctrl-hint="vm-suspended"]').textContent.includes('suspended'));
  assert.ok(list.querySelector('[data-vm-ctrl-hint="vm-pid-locked"]').textContent.includes('fully stopped'));

  ctrl.destroy();
  host.bridge.destroy();
});

test('alpha.6: progress substep/elapsed/timings, copyDiagnosticSummary via ui.copy, and result config/fallback/tips render properly', async () => {
  const uiCopyCalls = [];
  let failUiCopy = false;
  let fallbackCopiedText = '';
  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'en-US' }),
    'events.subscribe': () => ({ ok: true }),
    'ui.copy': (params) => {
      uiCopyCalls.push(params);
      if (failUiCopy) throw new Error('method not supported');
      return { ok: true };
    },
    'command.invoke': ({ command, args }) => {
      if (command === 'status') {
        return sampleStatus({
          host: { os: 'windows', arch: 'amd64', logicalCPUs: 16, totalRAMGB: 32, availableRAMGB: 20, gpus: [] },
        });
      }
      if (command === 'build') {
        return {
          operationId: args.operationId,
          status: 'running',
          operation: {
            operationId: args.operationId,
            mode: 'build',
            vmName: args.name,
            status: 'running',
            step: 'assemble',
            substep: 'Sealing Cryptex & linking Preboot KC',
            progress: 62,
            elapsedSeconds: 862,
            timings: [
              { step: 'download', label: 'Prepare inputs', durationSeconds: 12 },
              { step: 'prepare', label: 'Donor session & stage-kit', durationSeconds: 1150 },
            ],
            message: 'Assembling macOS 27 disk',
            cancelable: true,
          },
        };
      }
      if (command === 'operation-status') {
        return {
          operation: {
            operationId: args.operationId,
            mode: 'build',
            vmName: 'macos-goldengate',
            status: 'done',
            step: 'complete',
            progress: 100,
            elapsedSeconds: 5400,
            timings: [
              { step: 'download', label: 'Prepare inputs', durationSeconds: 12 },
              { step: 'assemble', label: 'Assemble macOS 27 disk', durationSeconds: 4200 },
            ],
            cancelable: false,
            result: {
              name: 'macos-goldengate',
              dir: 'D:\\VMs\\macos-goldengate',
              diskController: 'ahci',
              diskControllerFallback: 'reims-ctl does not support --disk-controller; fell back to ahci',
              cpus: 8,
              memory: '11G',
              resolution: '1920x1080',
              graphics: 'reims-vgpu',
              gpu: 'NVIDIA GeForce RTX 4080',
              reimsGPUInjected: true,
            },
          },
        };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc([
    'panel-progress',
    'op-title',
    'op-message',
    'op-substep',
    'op-elapsed',
    'op-timings',
    'op-percent',
    'op-progress-fill',
    'btn-copy-diag',
    'panel-result',
    'result-title',
    'result-config',
    'result-timings',
    'result-controller-fallback',
    'result-controller-fallback-text',
    'result-dir',
  ]);

  const ctrl = panel.createPanelController({
    bridge: host.bridge,
    doc,
    clipboard: { async writeText(txt) { fallbackCopiedText = txt; } },
    pollIntervalMs: 0,
    generateOperationId: () => 'op-diag-1',
  });
  await ctrl.init();
  ctrl.getState().gpu = 'NVIDIA GeForce RTX 4080';
  await ctrl.submit();

  assert.equal(doc.getElementById('op-substep').classList.contains('is-hidden'), false);
  assert.equal(doc.getElementById('op-substep').textContent, 'Sealing Cryptex & linking Preboot KC');
  assert.equal(doc.getElementById('op-elapsed').textContent, 'Elapsed 14m 22s');
  assert.equal(doc.getElementById('op-timings').children.length, 2);

  // Clicking copy button invokes host bridge ui.copy directly (not fallback clipboard)
  const diagRes = await ctrl.copyDiagnosticSummary();
  assert.equal(diagRes.ok, true);
  assert.equal(uiCopyCalls.length, 1);
  assert.equal(uiCopyCalls[0].text, diagRes.text);
  assert.equal(fallbackCopiedText, '', 'must prefer ui.copy over fallback clipboard');
  assert.ok(uiCopyCalls[0].text.includes('0.1.0-alpha.6'), 'diagnostics must include plugin version');
  assert.ok(uiCopyCalls[0].text.includes('Sealing Cryptex & linking Preboot KC'));
  assert.ok(uiCopyCalls[0].text.includes('14m 22s'));
  assert.ok(uiCopyCalls[0].text.includes('diskController=nvme'));
  assert.ok(uiCopyCalls[0].text.includes('graphics=reims-vgpu'));
  assert.ok(uiCopyCalls[0].text.includes('gpu=NVIDIA GeForce RTX 4080'));
  assert.equal(doc.getElementById('btn-copy-diag').textContent, 'Copied!');

  // Poll to completion and verify result config + fallback warning + timings + cleared substep
  await ctrl.pollOperationStatus();
  assert.equal(ctrl.getState().operation.substep, '', 'terminal state with omitted substep must clear stale substep');
  assert.equal(doc.getElementById('panel-result').classList.contains('is-hidden'), false);
  assert.equal(doc.getElementById('result-controller-fallback').classList.contains('is-hidden'), false);
  assert.ok(doc.getElementById('result-controller-fallback-text').textContent.includes('fell back to ahci'));
  const configTexts = doc.getElementById('result-config').children.map((c) => c.textContent);
  assert.ok(configTexts.includes('AHCI'));
  assert.ok(configTexts.includes('reims-vgpu'));
  assert.ok(configTexts.includes('NVIDIA GeForce RTX 4080'), 'result card must display actual GPU alongside graphics mode');
  assert.ok(configTexts.includes('GPU kexts injected'));
  assert.equal(doc.getElementById('result-timings').children.length, 2);

  // Diagnostics after completion keeps graphics & gpu separate and omits cleared substep
  failUiCopy = true;
  const fallbackRes = await ctrl.copyDiagnosticSummary();
  assert.equal(fallbackRes.ok, true);
  assert.equal(fallbackCopiedText, fallbackRes.text, 'must fall back to clipboard when ui.copy rejects');
  assert.ok(fallbackRes.text.includes('0.1.0-alpha.6'));
  assert.ok(fallbackRes.text.includes('graphics=reims-vgpu'));
  assert.ok(fallbackRes.text.includes('gpu=NVIDIA GeForce RTX 4080'));
  assert.equal(fallbackRes.text.includes('Sealing Cryptex'), false, 'cleared substep must not appear in summary');

  ctrl.destroy();
  host.bridge.destroy();
});

test('alpha.6: cacheSummary renders 4 buckets, uses inline confirmation without window.confirm, disables during active op, and handles errors', async () => {
  const clearCalls = [];
  let failClear = false;
  let activeOp = false;

  function makeCacheSummary(overrides = {}) {
    return Object.assign({
      cacheDir: 'D:\\Reims\\data\\plugins\\data\\reims.goldengate\\cache',
      workDir: 'D:\\Reims\\data\\plugins\\data\\reims.goldengate',
      totalBytes: 46042000000,
      activeOperation: activeOp,
      buckets: [
        { scope: 'downloads', bytes: 44000000000, fileCount: 3, items: [] },
        { scope: 'partial', bytes: 2000000000, fileCount: 1, items: [] },
        { scope: 'generated', bytes: 42000000, fileCount: 2, items: [] },
        { scope: 'staleWorkspaces', bytes: 0, fileCount: 0, items: [] },
      ],
    }, overrides);
  }

  let currentCacheSummary = makeCacheSummary();

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') {
        return sampleStatus({ cacheSummary: Object.assign({}, currentCacheSummary, { activeOperation: activeOp }) });
      }
      if (command === 'clear-cache') {
        clearCalls.push(args);
        if (failClear) throw new Error('disk locked');
        currentCacheSummary = makeCacheSummary({
          totalBytes: 44042000000,
          buckets: [
            { scope: 'downloads', bytes: 44000000000, fileCount: 3, items: [] },
            { scope: 'partial', bytes: 0, fileCount: 0, items: [] },
            { scope: 'generated', bytes: 42000000, fileCount: 2, items: [] },
            { scope: 'staleWorkspaces', bytes: 0, fileCount: 0, items: [] },
          ],
        });
        return {
          ok: true,
          freedBytes: 2000000000,
          removedCount: 1,
          removed: ['partial.part'],
          cacheSummary: currentCacheSummary,
        };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc([
    'cache-card',
    'cache-total-size',
    'cache-summary-sub',
    'cache-paths',
    'cache-dir-row',
    'cache-dir-val',
    'cache-work-dir-row',
    'cache-work-dir-val',
    'cache-buckets-list',
    'cache-confirm-bar',
    'cache-confirm-text',
    'btn-cache-confirm-yes',
    'btn-cache-confirm-no',
    'btn-cache-clean-selected',
    'btn-cache-clean-all',
    'cache-feedback',
    'cache-feedback-text',
  ]);

  const ctrl = panel.createPanelController({ bridge: host.bridge, doc, pollIntervalMs: 0 });
  await ctrl.init();

  assert.equal(doc.getElementById('cache-card').classList.contains('is-hidden'), false);
  assert.equal(doc.getElementById('cache-total-size').textContent, '46.04 GB');
  assert.equal(doc.getElementById('cache-buckets-list').children.length, 4);
  assert.equal(doc.getElementById('btn-cache-clean-selected').disabled, true, 'no bucket selected initially');
  assert.equal(doc.getElementById('btn-cache-clean-all').disabled, false);

  // Empty bucket (staleWorkspaces) must be disabled
  const staleBtn = doc.getElementById('cache-buckets-list').querySelector('[data-cache-clean-scope="staleWorkspaces"]');
  assert.equal(staleBtn.disabled, true);

  // Requesting cleanup opens inline confirmation (does NOT call RPC yet)
  ctrl.toggleCacheScope('partial', true);
  assert.equal(doc.getElementById('btn-cache-clean-selected').disabled, false);
  doc.getElementById('btn-cache-clean-selected').dispatchEvent('click');
  assert.equal(clearCalls.length, 0, 'must wait for inline confirmation');
  assert.equal(doc.getElementById('cache-confirm-bar').classList.contains('is-hidden'), false);
  assert.ok(doc.getElementById('cache-confirm-text').textContent.includes('2.00 GB'));

  // Canceling confirmation hides bar without calling RPC
  doc.getElementById('btn-cache-confirm-no').dispatchEvent('click');
  assert.equal(doc.getElementById('cache-confirm-bar').classList.contains('is-hidden'), true);
  assert.equal(clearCalls.length, 0);

  // Confirming executes clear-cache and updates cacheSummary + feedback
  ctrl.requestClearCache(['partial']);
  await ctrl.confirmClearCache();
  assert.deepEqual(clearCalls[0], { scopes: ['partial'], dataRoot: '' });
  assert.equal(doc.getElementById('cache-total-size').textContent, '44.04 GB');
  assert.equal(doc.getElementById('cache-feedback').classList.contains('gg-notice-ok'), true);
  assert.ok(doc.getElementById('cache-feedback-text').textContent.includes('2.00 GB'));

  // Error handling
  failClear = true;
  ctrl.requestClearCache(['all']);
  await ctrl.confirmClearCache();
  assert.equal(doc.getElementById('cache-feedback').classList.contains('gg-notice-error'), true);
  assert.ok(doc.getElementById('cache-feedback-text').textContent.includes('disk locked'));

  // Active operation disables all cleanup controls
  activeOp = true;
  await ctrl.refreshStatus();
  assert.equal(doc.getElementById('btn-cache-clean-all').disabled, true);

  ctrl.destroy();
  host.bridge.destroy();
});

test('alpha.6: spaceBudget dynamically computes work/target/same-volume expectations and clarifies default workDir', async () => {
  const fullBudget = {
    workSeparateOverheadGiB: 72,
    workSameVolumeOverheadGiB: 88,
    targetOverheadGiB: 8,
    sameVolumeDiskMultiplier: 2,
    sameVolumeExtraGiB: 8,
    defaultWorkSeparateGiB: 152,
    defaultWorkSameVolumeGiB: 168,
    targetMinFreeGiB: 120,
    cacheMissingBytes: 44000000000,
  };

  // 80 GiB -> separate 152, target 120, same-volume 168
  const b80 = panel.computeSpaceBudget({ minDiskSizeGiB: 80, spaceBudget: fullBudget }, 80);
  assert.deepEqual(b80, { sepGiB: 152, targetGiB: 120, sameGiB: 168, targetMinFreeGiB: 120, cacheMissingBytes: 44000000000 });

  // 128 GiB -> separate 200, target 136, same-volume 264
  const b128 = panel.computeSpaceBudget({ minDiskSizeGiB: 80, spaceBudget: Object.assign({}, fullBudget, { cacheMissingBytes: 0 }) }, 128);
  assert.deepEqual(b128, { sepGiB: 200, targetGiB: 136, sameGiB: 264, targetMinFreeGiB: 136, cacheMissingBytes: 0 });

  // 256 GiB -> separate 328, target 264, same-volume 520
  const b256 = panel.computeSpaceBudget({ minDiskSizeGiB: 80, spaceBudget: Object.assign({}, fullBudget, { cacheMissingBytes: 0 }) }, 256);
  assert.deepEqual(b256, { sepGiB: 328, targetGiB: 264, sameGiB: 520, targetMinFreeGiB: 264, cacheMissingBytes: 0 });

  // Graceful fallback when spaceBudget & cacheSummary are absent (legacy backend)
  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'en-US' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command }) => {
      if (command === 'status') {
        return sampleStatus({
          spaceBudget: Object.assign({}, fullBudget, { cacheMissingBytes: 44000000000 }),
        });
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc(['space-time-expectation', 'space-budget-note', 'desc-work-dir', 'cache-card']);
  const ctrl = panel.createPanelController({ bridge: host.bridge, doc, pollIntervalMs: 0 });
  await ctrl.init();

  assert.equal(doc.getElementById('cache-card').classList.contains('is-hidden'), true, 'cache card must hide when cacheSummary is absent');
  const noteEn = doc.getElementById('space-budget-note').textContent;
  assert.ok(noteEn.includes('200 GiB'), '128 GiB default separate work volume = 200 GiB');
  assert.ok(noteEn.includes('136 GiB'), '128 GiB default separate target volume = 136 GiB');
  assert.ok(noteEn.includes('264 GiB'), '128 GiB default same volume = 264 GiB');
  assert.ok(noteEn.includes('separate cache volume'), 'must clarify independent cache volume');
  assert.ok(noteEn.includes('~44 GB'));
  assert.ok(noteEn.includes('1.5–2 hours'));

  const workDirEn = doc.getElementById('desc-work-dir').textContent;
  assert.ok(workDirEn.includes('plugin data directory'), 'empty workDir must document plugin data directory');
  assert.equal(/system temp/i.test(workDirEn), false, 'empty workDir must not say system temp directory');

  host.dispatchFromHost({ type: 'reims:event', event: 'locale.changed', data: { locale: 'zh-CN', dir: 'ltr' } });
  const workDirZh = doc.getElementById('desc-work-dir').textContent;
  assert.ok(workDirZh.includes('插件数据目录'));
  assert.equal(workDirZh.includes('系统临时目录'), false);

  ctrl.destroy();
  host.bridge.destroy();
});

test('alpha.6 R1 #7: omitted substep on stage transition (assemble -> upload -> done/failed/canceled) clears stale substep', async () => {
  let pollIdx = 0;
  const pollResponses = [
    {
      operationId: 'op-substep-1',
      mode: 'build',
      vmName: 'macos-goldengate',
      status: 'running',
      step: 'upload',
      progress: 85,
      message: 'Registering VM',
      cancelable: true,
    },
    {
      operationId: 'op-substep-1',
      mode: 'build',
      vmName: 'macos-goldengate',
      status: 'done',
      step: 'complete',
      progress: 100,
      message: 'Done',
      cancelable: false,
      result: { name: 'macos-goldengate', dir: 'D:\\VMs\\macos-goldengate' },
    },
  ];

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'en-US' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'build') {
        return {
          operationId: args.operationId,
          status: 'running',
          operation: {
            operationId: args.operationId,
            mode: 'build',
            vmName: args.name,
            status: 'running',
            step: 'assemble',
            substep: 'Linking bootstrap KC',
            progress: 40,
            message: 'Assembling',
            cancelable: true,
          },
        };
      }
      if (command === 'operation-status') {
        const next = pollResponses[Math.min(pollIdx, pollResponses.length - 1)];
        pollIdx += 1;
        return { operation: next };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc(['panel-progress', 'op-substep']);
  const ctrl = panel.createPanelController({ bridge: host.bridge, doc, pollIntervalMs: 0, generateOperationId: () => 'op-substep-1' });
  await ctrl.init();
  await ctrl.submit();
  assert.equal(ctrl.getState().operation.substep, 'Linking bootstrap KC');
  assert.equal(doc.getElementById('op-substep').classList.contains('is-hidden'), false);

  // Transition assemble -> upload with omitted substep clears stale substep immediately
  await ctrl.pollOperationStatus();
  assert.equal(ctrl.getState().operation.step, 'upload');
  assert.equal(ctrl.getState().operation.substep, '');
  assert.equal(doc.getElementById('op-substep').classList.contains('is-hidden'), true);
  assert.equal(doc.getElementById('op-substep').textContent, '');

  // Transition upload -> done with omitted substep keeps substep empty
  await ctrl.pollOperationStatus();
  assert.equal(ctrl.getState().operation.status, 'done');
  assert.equal(ctrl.getState().operation.substep, '');

  // Also verify direct applyActiveOperation for failed & canceled with omitted substep
  ctrl.clearOperation();
  ctrl.applyActiveOperation({ operationId: 'op-f', status: 'running', step: 'assemble', substep: 'Old substep', progress: 50 });
  assert.equal(ctrl.getState().operation.substep, 'Old substep');
  ctrl.applyActiveOperation({ operationId: 'op-f', status: 'failed', step: 'assemble', progress: 50, error: 'boom' });
  assert.equal(ctrl.getState().operation.status, 'error');
  assert.equal(ctrl.getState().operation.substep, '');

  ctrl.clearOperation();
  ctrl.applyActiveOperation({ operationId: 'op-c', status: 'running', step: 'assemble', substep: 'Old substep 2', progress: 50 });
  ctrl.applyActiveOperation({ operationId: 'op-c', status: 'canceled', step: 'assemble', progress: 50 });
  assert.equal(ctrl.getState().operation.status, 'canceled');
  assert.equal(ctrl.getState().operation.substep, '');

  ctrl.destroy();
  host.bridge.destroy();
});

test('alpha.6 R1 #8: terminal poll and clear-cache success both trigger full refreshStatus to sync cache, spaceBudget, and cachedKDKPresent', async () => {
  let statusCalls = 0;
  let opActiveOnBackend = true;
  let cacheMissingBytes = 0;
  let cachedKDKPresent = true;

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') {
        statusCalls += 1;
        return sampleStatus({
          cachedKDKPresent,
          activeOperation: opActiveOnBackend ? {
            operationId: 'op-sync-1',
            mode: 'build',
            vmName: 'macos-goldengate',
            status: 'running',
            step: 'assemble',
            progress: 70,
            message: 'Building',
            cancelable: true,
          } : null,
          spaceBudget: {
            workSeparateOverheadGiB: 72,
            targetOverheadGiB: 8,
            sameVolumeDiskMultiplier: 2,
            sameVolumeExtraGiB: 8,
            targetMinFreeGiB: 120,
            cacheMissingBytes,
          },
          cacheSummary: {
            cacheDir: 'D:\\Reims\\data\\plugins\\data\\reims.goldengate\\cache',
            workDir: 'D:\\Reims\\data\\plugins\\data\\reims.goldengate',
            totalBytes: cacheMissingBytes > 0 ? 0 : 44000000000,
            activeOperation: opActiveOnBackend,
            buckets: [
              { scope: 'downloads', bytes: cacheMissingBytes > 0 ? 0 : 44000000000, fileCount: cacheMissingBytes > 0 ? 0 : 3, items: [] },
              { scope: 'partial', bytes: 0, fileCount: 0, items: [] },
              { scope: 'generated', bytes: 0, fileCount: 0, items: [] },
              { scope: 'staleWorkspaces', bytes: 0, fileCount: 0, items: [] },
            ],
          },
        });
      }
      if (command === 'operation-status') {
        opActiveOnBackend = false;
        return {
          operation: {
            operationId: args.operationId,
            mode: 'build',
            vmName: 'macos-goldengate',
            status: 'done',
            step: 'complete',
            progress: 100,
            cancelable: false,
            result: { name: 'macos-goldengate', dir: 'D:\\VMs\\macos-goldengate' },
          },
        };
      }
      if (command === 'clear-cache') {
        cacheMissingBytes = 44000000000;
        cachedKDKPresent = false;
        return {
          ok: true,
          freedBytes: 44000000000,
          removedCount: 3,
        };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc([
    'cache-card',
    'cache-total-size',
    'cache-buckets-list',
    'cache-confirm-bar',
    'btn-cache-clean-all',
    'space-budget-note',
  ]);
  const ctrl = panel.createPanelController({ bridge: host.bridge, doc, pollIntervalMs: 0 });
  await ctrl.init();
  assert.equal(statusCalls, 1);
  assert.equal(doc.getElementById('btn-cache-clean-all').disabled, true, 'must be disabled while activeOperation=true');

  // Poll transitions to done -> must auto-refresh status and re-enable cache cleanup
  await ctrl.pollOperationStatus();
  assert.equal(statusCalls, 2, 'terminal transition must trigger refreshStatus');
  assert.equal(ctrl.getState().status.cacheSummary.activeOperation, false);
  assert.equal(doc.getElementById('btn-cache-clean-all').disabled, false);

  ctrl.requestClearCache(['all']);
  assert.equal(doc.getElementById('cache-confirm-bar').classList.contains('is-hidden'), false, 'requestClearCache must open confirmation after op completes');

  // Confirming clear-cache -> must auto-refresh status to update spaceBudget.cacheMissingBytes & cachedKDKPresent
  await ctrl.confirmClearCache();
  assert.equal(statusCalls, 3, 'clear-cache success must trigger refreshStatus');
  assert.equal(ctrl.getState().status.spaceBudget.cacheMissingBytes, 44000000000);
  assert.equal(ctrl.getState().status.cachedKDKPresent, false);
  assert.equal(panel.validateForm(ctrl.getState()).kdkRequired, true);
  assert.ok(doc.getElementById('space-budget-note').textContent.includes('44.00 GB'));

  ctrl.destroy();
  host.bridge.destroy();
});

test('alpha.6 R1 #11: low availableRAMGB (2 GiB / 6 GiB) warns about tight memory instead of recommending >=4 GB', async () => {
  assert.equal(panel.isAvailableMemoryTight({ totalRAMGB: 16, availableRAMGB: 2 }), true);
  assert.equal(panel.isAvailableMemoryTight({ totalRAMGB: 16, availableRAMGB: 6 }), true);
  assert.equal(panel.isAvailableMemoryTight({ totalRAMGB: 32, availableRAMGB: 8 }), false);
  assert.equal(panel.isAvailableMemoryTight({ totalRAMGB: 32, availableRAMGB: 16 }), false);

  for (const avail of [2, 6]) {
    const host = createMockHost({
      hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
      'events.subscribe': () => ({ ok: true }),
      'command.invoke': ({ command }) => {
        if (command === 'status') {
          return sampleStatus({
            host: { os: 'windows', arch: 'amd64', logicalCPUs: 8, totalRAMGB: 16, availableRAMGB: avail, gpus: [] },
          });
        }
        throw new Error(`Unexpected command ${command}`);
      },
    });
    const doc = createMinimalDoc(['desc-mem']);
    const ctrl = panel.createPanelController({ bridge: host.bridge, doc, pollIntervalMs: 0 });
    await ctrl.init();

    assert.equal(ctrl.getState().memGB, 4, 'form defaults to minimum 4 GB');
    const descMem = doc.getElementById('desc-mem');
    assert.equal(descMem.classList.contains('gg-warn-text'), true);
    assert.ok(descMem.textContent.includes('可用内存偏紧'), `avail=${avail} must show zh-CN tight memory warning`);
    assert.equal(descMem.textContent.includes('建议分配'), false, `avail=${avail} must not label 4 GB as recommended`);

    host.dispatchFromHost({ type: 'reims:event', event: 'locale.changed', data: { locale: 'en-US', dir: 'ltr' } });
    assert.ok(descMem.textContent.includes('available memory is tight'), `avail=${avail} must show en-US tight memory warning`);
    assert.equal(/\brecommended\b/i.test(descMem.textContent), false, `avail=${avail} must not label 4 GB as recommended in en-US`);

    ctrl.destroy();
    host.bridge.destroy();
  }
});

test('alpha.6 R2-3: cancel RPC returning terminal canceled directly clears stale substep, refreshes status, and unlocks cache cleanup confirmation', async () => {
  let statusCalls = 0;
  let opActiveOnBackend = true;

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'zh-CN' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') {
        statusCalls += 1;
        return sampleStatus({
          activeOperation: opActiveOnBackend ? {
            operationId: 'op-cancel-direct-1',
            mode: 'build',
            vmName: 'macos-goldengate',
            status: 'running',
            step: 'assemble',
            substep: 'Sealing Cryptex & linking Preboot KC',
            progress: 65,
            message: 'Assembling macOS 27 disk',
            cancelable: true,
          } : null,
          cacheSummary: {
            cacheDir: 'D:\\Reims\\data\\plugins\\data\\reims.goldengate\\cache',
            workDir: 'D:\\Reims\\data\\plugins\\data\\reims.goldengate',
            totalBytes: 44000000000,
            activeOperation: opActiveOnBackend,
            buckets: [
              { scope: 'downloads', bytes: 44000000000, fileCount: 3, items: [] },
              { scope: 'partial', bytes: 0, fileCount: 0, items: [] },
              { scope: 'generated', bytes: 0, fileCount: 0, items: [] },
              { scope: 'staleWorkspaces', bytes: 0, fileCount: 0, items: [] },
            ],
          },
        });
      }
      if (command === 'cancel') {
        assert.deepEqual(args, { operationId: 'op-cancel-direct-1' });
        opActiveOnBackend = false;
        // Direct terminal response omitting substep
        return { ok: true, operationId: 'op-cancel-direct-1', status: 'canceled' };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc([
    'panel-progress',
    'panel-canceled',
    'canceled-title',
    'op-substep',
    'cache-card',
    'cache-busy-bar',
    'btn-cache-refresh',
    'cache-total-size',
    'cache-buckets-list',
    'cache-confirm-bar',
    'cache-confirm-text',
    'btn-cache-clean-all',
  ]);
  const ctrl = panel.createPanelController({ bridge: host.bridge, doc, pollIntervalMs: 0 });
  await ctrl.init();

  assert.equal(statusCalls, 1);
  assert.equal(ctrl.getState().operation.substep, 'Sealing Cryptex & linking Preboot KC');
  assert.equal(ctrl.getState().status.cacheSummary.activeOperation, true);
  assert.equal(doc.getElementById('btn-cache-clean-all').disabled, true);
  assert.equal(doc.getElementById('cache-busy-bar').classList.contains('is-hidden'), true, 'local active op should not show external busy banner');

  // Cancel returns terminal canceled directly (omitting substep)
  await ctrl.cancel();

  assert.equal(ctrl.getState().operation.status, 'canceled');
  assert.equal(ctrl.getState().operation.substep, '', 'direct cancel terminal response must clear stale substep');
  assert.equal(ctrl.getState().canceling, false);
  assert.equal(statusCalls, 2, 'direct cancel terminal response must automatically trigger refreshStatus');
  assert.equal(ctrl.getState().status.cacheSummary.activeOperation, false);
  assert.equal(doc.getElementById('btn-cache-clean-all').disabled, false);

  // Cache cleanup confirmation bar must now open cleanly
  ctrl.requestClearCache(['all']);
  assert.equal(doc.getElementById('cache-confirm-bar').classList.contains('is-hidden'), false);

  ctrl.destroy();
  host.bridge.destroy();
});

test('alpha.6 R2-3: direct terminal submit (build/import) refreshes status & clears substep, and cross-process cache busy offers refresh button', async () => {
  let statusCalls = 0;
  let externalBusy = true;
  let submitCount = 0;

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'en-US' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') {
        statusCalls += 1;
        return sampleStatus({
          activeOperation: null,
          cacheSummary: {
            cacheDir: 'D:\\Reims\\data\\plugins\\data\\reims.goldengate\\cache',
            workDir: 'D:\\Reims\\data\\plugins\\data\\reims.goldengate',
            totalBytes: 2000000000,
            activeOperation: externalBusy,
            buckets: [
              { scope: 'downloads', bytes: 0, fileCount: 0, items: [] },
              { scope: 'partial', bytes: 2000000000, fileCount: 1, items: [] },
              { scope: 'generated', bytes: 0, fileCount: 0, items: [] },
              { scope: 'staleWorkspaces', bytes: 0, fileCount: 0, items: [] },
            ],
          },
        });
      }
      if (command === 'build') {
        submitCount += 1;
        externalBusy = false;
        return {
          operationId: args.operationId,
          status: 'done',
          operation: {
            operationId: args.operationId,
            mode: 'build',
            vmName: args.name,
            status: 'done',
            step: 'complete',
            progress: 100,
            cancelable: false,
            result: { name: args.name, dir: 'D:\\VMs\\macos-goldengate' },
          },
        };
      }
      if (command === 'import') {
        submitCount += 1;
        return {
          operationId: args.operationId,
          status: 'failed',
          operation: {
            operationId: args.operationId,
            mode: 'import',
            vmName: args.name,
            status: 'failed',
            step: 'prepare',
            progress: 10,
            error: 'disk missing',
            cancelable: false,
          },
        };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc([
    'cache-card',
    'cache-busy-bar',
    'cache-busy-text',
    'btn-cache-refresh',
    'cache-total-size',
    'cache-buckets-list',
    'cache-confirm-bar',
    'btn-cache-clean-all',
  ]);

  const ctrl = panel.createPanelController({ bridge: host.bridge, doc, pollIntervalMs: 0 });
  await ctrl.init();

  // Cross-process busy (cacheSummary.activeOperation=true, no local active operation)
  assert.equal(statusCalls, 1);
  assert.equal(doc.getElementById('btn-cache-clean-all').disabled, true);
  assert.equal(doc.getElementById('cache-busy-bar').classList.contains('is-hidden'), false, 'cross-process busy must show refresh bar');
  assert.equal(doc.getElementById('btn-cache-refresh').disabled, false);

  // Clicking cache refresh button re-checks lock status and unlocks cleanup once external op finishes
  externalBusy = false;
  doc.getElementById('btn-cache-refresh').dispatchEvent('click');
  await new Promise((resolve) => setTimeout(resolve, 10));
  assert.equal(statusCalls, 2);
  assert.equal(doc.getElementById('cache-busy-bar').classList.contains('is-hidden'), true);
  assert.equal(doc.getElementById('btn-cache-clean-all').disabled, false);

  // Build submit returning terminal done directly must trigger refreshStatus
  await ctrl.submit();
  assert.equal(submitCount, 1);
  assert.equal(ctrl.getState().operation.status, 'done');
  assert.equal(ctrl.getState().operation.substep, '');
  assert.equal(statusCalls, 3, 'direct terminal build response must trigger refreshStatus');

  // Import submit returning terminal failed directly must also trigger refreshStatus
  ctrl.clearOperation();
  ctrl.setMode('import');
  ctrl.setPath('diskPath', 'D:\\Disks\\macos27.qcow2');
  ctrl.setPath('efiDir', 'D:\\Boot\\EFI');
  await ctrl.submit();
  assert.equal(submitCount, 2);
  assert.equal(ctrl.getState().operation.status, 'error');
  assert.equal(ctrl.getState().operation.substep, '');
  assert.equal(statusCalls, 4, 'direct terminal import response must trigger refreshStatus');

  ctrl.destroy();
  host.bridge.destroy();
});

test('alpha.6 R2-6: result card shows graphics and gpu side by side, and diagnostics output diskController=unknown when result omits diskController', async () => {
  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'en-US' }),
    'events.subscribe': () => ({ ok: true }),
    'ui.copy': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') return sampleStatus();
      if (command === 'import') {
        return {
          operationId: args.operationId,
          status: 'done',
          operation: {
            operationId: args.operationId,
            mode: 'import',
            vmName: args.name,
            status: 'done',
            step: 'complete',
            progress: 100,
            cancelable: false,
            result: {
              name: args.name,
              dir: 'D:\\VMs\\legacy-vm',
              // diskController intentionally omitted (legacy runtime cannot probe)
              cpus: 8,
              memory: '16G',
              resolution: '1920x1080',
              graphics: 'reims-vgpu',
              gpu: 'AMD Radeon RX 7900 XTX',
              reimsGPUInjected: true,
            },
          },
        };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc(['panel-result', 'result-title', 'result-config', 'result-dir']);
  const ctrl = panel.createPanelController({ bridge: host.bridge, doc, pollIntervalMs: 0 });
  await ctrl.init();
  ctrl.setMode('import');
  ctrl.setDiskController('virtio');
  ctrl.setPath('diskPath', 'D:\\Disks\\macos27.qcow2');
  ctrl.setPath('efiDir', 'D:\\Boot\\EFI');
  await ctrl.submit();

  // Result card displays both graphics mode and actual GPU side by side
  const configTexts = doc.getElementById('result-config').children.map((c) => c.textContent);
  assert.ok(configTexts.includes('reims-vgpu'), 'result card must show graphics mode');
  assert.ok(configTexts.includes('AMD Radeon RX 7900 XTX'), 'result card must show actual GPU alongside graphics mode');

  // Changing form controller AFTER completion must not alter requestedDiskController in diagnostics
  ctrl.setDiskController('ahci');
  const diag = await ctrl.copyDiagnosticSummary();
  assert.equal(diag.ok, true);
  assert.ok(diag.text.includes('diskController=unknown'), `expected diskController=unknown in:\n${diag.text}`);
  assert.ok(diag.text.includes('requestedDiskController=virtio'), `expected requestedDiskController=virtio in:\n${diag.text}`);
  assert.equal(diag.text.includes('requestedDiskController=ahci'), false, 'must not reflect post-completion form edit');
  assert.equal(diag.text.includes('diskController=virtio'), false, 'must not masquerade form option as effective diskController');

  // Direct pure-function check: submitted requestedDiskController preserved, recovered op omits it
  const directSummary = panel.buildDiagnosticSummary({
    status: sampleStatus(),
    mode: 'import',
    diskController: 'ahci',
    operation: {
      mode: 'import',
      vmName: 'legacy-vm',
      status: 'done',
      step: 'complete',
      progress: 100,
      requestedDiskController: 'virtio',
      result: {
        name: 'legacy-vm',
        dir: 'D:\\VMs\\legacy-vm',
        diskController: '',
        graphics: 'reims-vgpu',
        gpu: 'AMD Radeon RX 7900 XTX',
      },
    },
  });
  assert.ok(directSummary.includes('diskController=unknown'));
  assert.ok(directSummary.includes('requestedDiskController=virtio'));
  assert.equal(directSummary.includes('diskController=virtio'), false);

  const recoveredSummary = panel.buildDiagnosticSummary({
    status: sampleStatus(),
    mode: 'import',
    diskController: 'ahci',
    operation: {
      mode: 'import',
      vmName: 'recovered-vm',
      status: 'done',
      step: 'complete',
      progress: 100,
      result: {
        name: 'recovered-vm',
        dir: 'D:\\VMs\\recovered-vm',
        diskController: '',
      },
    },
  });
  assert.ok(recoveredSummary.includes('diskController=unknown'));
  assert.equal(recoveredSummary.includes('requestedDiskController='), false, 'recovered op without original request must omit requestedDiskController');

  ctrl.destroy();
  host.bridge.destroy();
});

test('alpha.6 R2-3: late cancel response from an older operation cannot overwrite a newer running operation or stop its polling', async () => {
  let resolveOldCancel;
  let newOpStatusCalls = 0;

  const host = createMockHost({
    hello: () => ({ bridgeApi: '1.0.0', locale: 'en-US' }),
    'events.subscribe': () => ({ ok: true }),
    'command.invoke': ({ command, args }) => {
      if (command === 'status') {
        return sampleStatus({
          activeOperation: null,
        });
      }
      if (command === 'import') {
        return {
          operationId: args.operationId,
          status: 'running',
          operation: {
            operationId: args.operationId,
            mode: 'import',
            vmName: args.name,
            status: 'running',
            step: 'prepare',
            progress: 10,
            cancelable: true,
          },
        };
      }
      if (command === 'cancel') {
        return new Promise((resolve) => {
          resolveOldCancel = () => resolve({ ok: true, operationId: args.operationId, status: 'canceled' });
        });
      }
      if (command === 'operation-status') {
        if (args.operationId === 'op-new') {
          newOpStatusCalls += 1;
          return {
            operation: {
              operationId: 'op-new',
              mode: 'import',
              vmName: 'new-vm',
              status: 'done',
              step: 'complete',
              progress: 100,
              cancelable: false,
              result: { name: 'new-vm', dir: 'D:\\VMs\\new-vm', diskController: 'nvme' },
            },
          };
        }
        return {
          operation: {
            operationId: args.operationId,
            mode: 'import',
            vmName: 'old-vm',
            status: 'canceled',
            step: 'prepare',
            progress: 10,
            cancelable: false,
          },
        };
      }
      throw new Error(`Unexpected command ${command}`);
    },
  });

  const doc = createMinimalDoc(['panel-progress', 'panel-result', 'panel-canceled']);
  const ctrl = panel.createPanelController({ bridge: host.bridge, doc, pollIntervalMs: 0 });
  await ctrl.init();
  ctrl.setMode('import');
  ctrl.getState().name = 'old-vm';
  ctrl.setPath('diskPath', 'D:\\Disks\\old.qcow2');
  ctrl.setPath('efiDir', 'D:\\Boot\\EFI');
  await ctrl.submit();
  const oldOpId = ctrl.getState().operation.operationId;

  // Start cancel (in-flight), then poll delivers terminal canceled for old-vm
  const oldCancelPromise = ctrl.cancel();
  await ctrl.pollOperationStatus({ force: true });
  assert.equal(ctrl.getState().operation.status, 'canceled');

  // User starts a new operation before old cancel RPC resolves
  ctrl.clearOperation();
  ctrl.getState().name = 'new-vm';
  ctrl.setPath('diskPath', 'D:\\Disks\\new.qcow2');
  ctrl.setPath('efiDir', 'D:\\Boot\\EFI');
  await ctrl.submit();
  const newOpId = ctrl.getState().operation.operationId;
  assert.notEqual(newOpId, oldOpId);
  assert.equal(ctrl.getState().operation.status, 'running');
  assert.equal(ctrl.getState().operation.vmName, 'new-vm');

  // Deliver the delayed cancel response for oldOpId
  resolveOldCancel();
  await oldCancelPromise;

  // New operation must remain untouched and running
  assert.equal(ctrl.getState().operation.operationId, newOpId);
  assert.equal(ctrl.getState().operation.vmName, 'new-vm');
  assert.equal(ctrl.getState().operation.status, 'running');

  // Override opId check by polling new operation directly
  ctrl.getState().operation.operationId = 'op-new';
  await ctrl.pollOperationStatus({ force: true });
  assert.equal(newOpStatusCalls, 1);
  assert.equal(ctrl.getState().operation.status, 'done');

  ctrl.destroy();
  host.bridge.destroy();
});
