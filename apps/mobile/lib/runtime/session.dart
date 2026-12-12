import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:isolate';

import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:device_info_plus/device_info_plus.dart';
import 'package:path_provider/path_provider.dart';
import 'package:package_info_plus/package_info_plus.dart';
import 'package:sailry_bridge/api.dart';
import 'package:sailry_bridge/api/connection.dart';
import 'package:sailry_bridge/api/conversation.dart';
import 'package:sailry_bridge/bridge.dart';
import 'package:shared_preferences/shared_preferences.dart';

import '../demo/connection.dart';
import '../l10n/strings.dart';
import 'json.dart';
import 'background.dart';
import 'ports.dart';
import 'local_store.dart';
import 'query_cache.dart';

typedef CommandHandler =
    Future<Map<String, dynamic>> Function(
      String kind,
      Map<String, dynamic>? data,
    );

/// Content fingerprint for a host's notice list covering all fields that
/// affect badge counts, read state, or OS notification sync.
String notificationsSignature(List<Map<String, dynamic>> list) {
  if (list.isEmpty) return '';
  final buffer = StringBuffer();
  for (final notice in list) {
    buffer
      ..write(notice['id'])
      ..write('|')
      ..write(notice['read'] == true ? '1' : '0')
      ..write('|')
      ..write(notice['kind'] ?? '')
      ..write('|')
      ..write(notice['timestamp_ms'] ?? '')
      ..write('|')
      ..write(notice['title'] ?? '')
      ..write('|')
      ..write(notice['message'] ?? '')
      ..write('\u0000');
  }
  return buffer.toString();
}

String _addressRouteKey(Map<String, dynamic> address) {
  final target = text(address['id']);
  final entry = text(object(address['route'])['entry'], target);
  return entry == target ? target : '$entry/$target';
}

/// Presentation lifetime only. Client and Link own trust and projections.
class AppSession extends ChangeNotifier with WidgetsBindingObserver {
  AppSession({this.createDemo = DemoConnection.new})
    : _initialize = initializeBridge,
      _openController = _open,
      _savedPeers = _hasSavedPeers,
      _demoPreferences = SharedPreferencesAsync(),
      _persistCache = true;

  @visibleForTesting
  AppSession.test({
    List<HostConnection> hosts = const [],
    this.createDemo = DemoConnection.new,
    this.controller,
    this.ready = true,
    Future<void> Function()? initialize,
    Future<Controller> Function(String, bool)? openController,
    Future<bool> Function(String)? savedPeers,
    SharedPreferencesAsync? preferences,
    this.cache,
  }) : _persistCache = false,
       _initialize = initialize ?? initializeBridge,
       _openController = openController ?? _open,
       _savedPeers = savedPeers ?? ((_) async => true),
       _demoPreferences = preferences {
    _hosts.addAll(hosts);
    _selected = hosts.firstOrNull?.id;
    for (final host in _hosts) {
      host.addListener(_changed);
    }
  }

  final Future<void> Function() _initialize;
  final Future<Controller> Function(String, bool) _openController;
  final Future<bool> Function(String) _savedPeers;
  final DemoConnectionFactory createDemo;
  final SharedPreferencesAsync? _demoPreferences;
  static const _demoEnabledKey = 'hosts.demo.enabled';
  static const _demoSelectedKey = 'hosts.demo.selected';
  Translator _translate = tr;

  /// The data layer pages read before their live observations arrive.
  /// Production opens it beside the controller profile at [start].
  QueryCache? cache;
  final bool _persistCache;

  bool _internet = true;
  Future<Controller>? _opening;
  Timer? _peerPoll;
  Future<void>? _peerRefresh;

  // This is only a startup hint. Link still validates and owns the peer record.
  static Future<bool> _hasSavedPeers(String path) async {
    final file = File('$path${Platform.pathSeparator}peers.json');
    if (!await file.exists()) return false;
    try {
      if (await file.length() > 1024 * 1024) return true;
      final record = object(jsonDecode(await file.readAsString()));
      final peers = record['peers'];
      return peers is! List ||
          peers.any((peer) => peer is! Map || peer['removed'] != true);
    } catch (_) {
      return true;
    }
  }

  void localize(Translator translate) {
    _translate = translate;
    for (final host in _hosts.where((host) => host.isDemo)) {
      host._label = translate('demoHost');
    }
  }

  final background = BackgroundConnection();
  final ValueNotifier<Object?> startupError = ValueNotifier<Object?>(null);
  static Future<Controller> _open(String path, bool internet) async {
    final package = await PackageInfo.fromPlatform();
    final owner = await Controller.open(
      path: path,
      softwareVersion: package.version,
      internet: internet,
      relays: const [],
    );
    try {
      final info = DeviceInfoPlugin();
      String name;
      if (Platform.isAndroid) {
        final android = await info.androidInfo;
        name = android.name.trim().isEmpty ? android.model : android.name;
      } else if (Platform.isIOS) {
        name = (await info.iosInfo).name;
      } else {
        name = Platform.localHostname;
      }
      await owner.setName(name: name);
    } catch (error) {
      // A missing platform display name must not prevent reconnecting trusted peers.
      debugPrint('Device name unavailable: $error');
    }
    return owner;
  }

  Controller? controller;
  String profilePath = '';
  bool ready = false;
  bool loading = false;
  Object? error;
  bool _closed = false;
  final List<HostConnection> _hosts = [];
  final Map<HostConnection, Future<void>> _removals = {};
  Future<void> _hostChanges = Future.value();
  String? _selected;
  String? _project;
  String? _worktree;

  List<HostConnection> get hosts => List.unmodifiable(_hosts);
  HostConnection? get selectedHost => host(_selected);
  HostConnection? get selectedDesktop => host(selectedHost?.entryId);
  // null selects all projects on the current host; the empty string selects
  // unassigned conversations. Explicit detail routes retain their own owner.
  String? get selectedProjectId => _project;
  String? get selectedWorktreeId {
    if (_project == null || _project!.isEmpty) return null;
    final trees = objects(
      selectedHost?.snapshot['worktrees'],
    ).where((tree) => tree['project'] == _project);
    final tree =
        trees.where((tree) => tree['id'] == _worktree).firstOrNull ??
        trees.where((tree) => tree['main'] == true).firstOrNull ??
        trees.firstOrNull;
    return tree?['id'] as String?;
  }

  bool isRemovingHost(HostConnection target) => _removals.containsKey(target);
  // The saved demo stays selectable without entering the live resource catalog.
  List<HostConnection> get resourceHosts {
    final demo = selectedHost?.isDemo == true;
    return List.unmodifiable(_hosts.where((host) => host.isDemo == demo));
  }

  HostConnection? host(String? id) =>
      _hosts.where((value) => value.id == id).firstOrNull;

  static AppSession of(BuildContext context) => maybeOf(context)!;
  static AppSession? maybeOf(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<SessionScope>()?.notifier;

  Future<void> start({String? path, bool internet = true}) async {
    if (loading || ready || _closed) return;
    loading = true;
    error = null;
    _changed();
    try {
      _internet = internet;
      profilePath =
          path ??
          '${(await getApplicationSupportDirectory()).path}${Platform.pathSeparator}controller';
      if (_closed) return;
      if (_persistCache) {
        cache ??= QueryCache(
          store: LocalStore.open(File(profilePath).parent.path),
        );
      }
      final demo = await _demoPreferences?.getBool(_demoEnabledKey) ?? false;
      final selected =
          await _demoPreferences?.getBool(_demoSelectedKey) ?? false;
      if (_closed) return;
      if (demo) {
        _addDemo();
        if (!selected) _selected = null;
      }
      // The demo never uses Link or the controller profile, but it must not
      // hide genuine peers: saved trust reconnects beside it. A fresh
      // installation can reach pairing before any native transport starts.
      if (await _savedPeers(profilePath)) {
        await _restoreHosts();
        if (_closed) return;
        try {
          await _ensureController();
        } catch (_) {
          // A selected demo needs no native transport, so a failed start
          // leaves it usable; genuine peers return at the next start.
          if (!(demo && selected) || _closed) rethrow;
        }
      } else {
        await cache?.removeScope(hostCachePrefix);
      }
      if (_closed) return;
      _selected ??= _hosts.firstOrNull?.id;
      WidgetsBinding.instance.addObserver(this);
      ready = true;
      unawaited(refreshHosts(refreshConnections: false));
    } catch (failure, stack) {
      debugPrint('Startup failed: $failure\n$stack');
      if (!_closed) error = failure;
      await _release();
    } finally {
      loading = false;
      _changed();
    }
  }

  /// Lists the hosts last seen with their cached views while Link starts, so
  /// the first frame is the previous catalog rather than an empty page. Each
  /// stays disconnected until the saved peer reconnects and replaces its view.
  Future<void> _restoreHosts() async {
    final store = cache;
    if (store == null) return;
    for (final key in await store.persistedKeys(hostCachePrefix)) {
      if (!key.endsWith('/address')) continue;
      final scope = key.substring(0, key.length - 'address'.length);
      final id = hostIdFromScope(scope);
      if (id == null || host(id) != null) continue;
      final address = await store.read('${scope}address', rawText);
      final view = await store.read('${scope}view', jsonObject);
      if (_closed) return;
      if (address == null || view == null || host(id) != null) continue;
      final Map<String, dynamic> decoded;
      try {
        decoded = object(jsonDecode(address));
      } on FormatException {
        await store.removeScope(scope);
        continue;
      }
      final restored = HostConnection._(id, address, null)
        ..cache = store
        .._prefetchConversations = _persistCache
        .._restored = true
        .._applyPeerMetadata(decoded);
      if (restored._nativeInvalid) {
        restored.dispose();
        continue;
      }
      restored._applyView(view, live: false);
      unawaited(restored._restorePreviews());
      restored.addListener(_changed);
      _hosts.add(restored);
      _selected ??= id;
    }
    _changed();
  }

  Future<Controller> _ensureController() async {
    if (_closed) throw StateError('controller is closed');
    final current = controller;
    if (current != null) return current;
    return _opening ??= _startController().whenComplete(() => _opening = null);
  }

  Future<Controller> _startController() async {
    await _initialize();
    if (_closed) throw StateError('controller is closed');
    await background.initialize();
    if (_closed) throw StateError('controller is closed');
    final bootWatch = Stopwatch()..start();
    final opened = await _openController(profilePath, _internet);
    debugPrint(
      'Sailry startup: openController ${bootWatch.elapsedMilliseconds}ms',
    );
    var registered = false;
    try {
      if (_closed) {
        throw StateError('controller is closed');
      }
      controller = opened;
      registered = true;
      // Saved direct hosts are available without waiting for their networks.
      // Resource routes arrive through the normal background directory refresh.
      final addresses = await opened.savedPeers();
      debugPrint(
        'Sailry startup: savedPeers(${addresses.length}) ${bootWatch.elapsedMilliseconds}ms',
      );
      if (_closed || controller != opened) {
        throw StateError('controller is closed');
      }
      for (final address in addresses) {
        await _connect(address, opened, select: false);
      }
      if (_closed || controller != opened) {
        throw StateError('controller is closed');
      }
      // A routed cache stays while its entry is trusted. The resource
      // directory will confirm or remove the route after startup.
      for (final stale in [
        for (final host in _hosts)
          if (host._restored &&
              (!host.routed || this.host(host.entryId)?._restored != false))
            host,
      ]) {
        await _remove(stale, opened, forget: false);
      }
      _peerPoll?.cancel();
      _peerPoll = Timer.periodic(const Duration(seconds: 10), (_) {
        unawaited(refreshHosts());
      });
      if (ready) unawaited(refreshHosts(refreshConnections: false));
      return opened;
    } catch (_) {
      if (controller == opened) {
        await _release();
      } else if (!registered) {
        try {
          await opened.close();
        } finally {
          opened.dispose();
        }
      }
      rethrow;
    }
  }

  Future<HostConnection> pair(String ticket) async {
    if (_closed || !ready) {
      throw StateError('controller is not ready');
    }
    final owner = await _ensureController();
    return _change(owner, () async {
      final address = await owner.pair(ticket: ticket.trim());
      return _connect(address, owner, replaceDisconnected: true);
    });
  }

  Future<String> controllerIdentity(HostConnection host) async {
    if (host.isDemo) return jsonEncode(DemoConnection.controllerId);
    final owner = controller;
    if (owner == null) throw StateError('controller is not ready');
    return owner.id();
  }

  static ({String pin, String origin}) parseDesktopPairingQR(String payload) {
    if (payload.length > 2048) throw const FormatException();
    final uri = Uri.parse(payload);
    final fields = uri.queryParametersAll;
    if (uri.scheme != 'sailry' ||
        uri.authority != 'pair' ||
        uri.path.isNotEmpty ||
        uri.hasFragment ||
        fields.keys.any(
          (key) => !const {'role', 'code', 'origin'}.contains(key),
        ) ||
        fields.values.any((values) => values.length != 1)) {
      throw const FormatException();
    }
    final role = fields['role']?.single;
    if (role == 'executor' || role == 'host') {
      throw const BridgeFailure(
        code: 'wrong_target',
        message: 'Executor invitation',
      );
    }
    final pin = fields['code']?.single ?? '';
    if (role != 'remote' ||
        !RegExp(r'^[0-9]{6}$').hasMatch(pin) ||
        pin == DemoConnection.pairingCode) {
      throw const FormatException();
    }
    final origin = (fields['origin']?.single ?? '').trim();
    if (origin.isNotEmpty) {
      final originUri = Uri.tryParse(origin);
      if (originUri == null ||
          (originUri.scheme != 'https' && originUri.scheme != 'http') ||
          originUri.host.isEmpty) {
        throw const FormatException();
      }
    }
    return (pin: pin, origin: origin);
  }

  Future<HostConnection> pairDesktopQR(String payload) {
    final parsed = parseDesktopPairingQR(payload);
    return pairPin(parsed.pin, origin: parsed.origin);
  }

  Future<HostConnection> pairPin(String pin, {String origin = ''}) async {
    if (_closed || !ready) {
      throw StateError('controller is not ready');
    }
    // Reserved locally before opening a controller or resolving any pairing code.
    if (pin.trim() == DemoConnection.pairingCode) {
      return _change(controller, () async {
        await _demoPreferences?.setBool(_demoEnabledKey, true);
        await _demoPreferences?.setBool(_demoSelectedKey, true);
        if (_closed) throw StateError('controller is closed');
        final demo = _addDemo();
        selectHost(demo.id);
        return demo;
      });
    }
    final owner = await _ensureController();
    return _change(owner, () async {
      final address = await owner.pairPin(origin: origin, pin: pin.trim());
      return _connect(address, owner, replaceDisconnected: true);
    });
  }

  HostConnection _addDemo() {
    final existing = host(DemoConnection.hostId);
    if (existing != null) return existing;
    final connection = createDemo(translate: (key) => _translate(key));
    final demo = HostConnection._(DemoConnection.hostId, '', connection)
      .._label = _translate('demoHost')
      ..snapshot = connection.snapshot
      ..info = connection.info
      ..connected = true;
    demo.addListener(_changed);
    _hosts.add(demo);
    _selected ??= demo.id;
    unawaited(demo.watch());
    _changed();
    return demo;
  }

  Future<T> _change<T>(Controller? owner, Future<T> Function() action) {
    // Pairing reveals its peer only after persisting trust, so local pairing
    // changes must serialize before starting the native operation.
    final pending = _hostChanges.then((_) {
      if (_closed || !ready || controller != owner) {
        throw StateError('controller is not ready');
      }
      return action();
    });
    _hostChanges = pending.then<void>((_) {}, onError: (Object _) {});
    return pending;
  }

  /// Reconciles Link's authenticated directory without changing the selected
  /// host or forgetting source-only peers under a new local removal intent.
  Future<void> refreshHosts({bool refreshConnections = true}) {
    final owner = controller;
    if (_closed || !ready || owner == null) return Future.value();
    return _peerRefresh ??=
        (() async {
              // Remote directory reads must not hold up local removal. The
              // queue identity also invalidates reads spanning a pairing change.
              final barrier = _hostChanges;
              await barrier;
              if (_closed ||
                  controller != owner ||
                  !identical(_hostChanges, barrier)) {
                return;
              }
              final addresses = await owner.peers();
              if (_closed ||
                  controller != owner ||
                  !identical(_hostChanges, barrier)) {
                return;
              }
              await _change(owner, () async {
                final ids = <String>{};
                final incomplete = <String>{};
                for (final address in addresses) {
                  final decoded = object(jsonDecode(address));
                  final id = _addressRouteKey(decoded);
                  if (id.isEmpty) {
                    throw const FormatException('endpoint has no identity');
                  }
                  ids.add(id);
                  if (decoded['resource_routes_incomplete'] == true) {
                    incomplete.add(id);
                  }
                }
                for (final target in List.of(_hosts)) {
                  if (!target.isDemo &&
                      !ids.contains(target.id) &&
                      !(target._restored &&
                          target.routed &&
                          incomplete.contains(target.entryId))) {
                    await _remove(target, owner, forget: false);
                  }
                }
                for (final address in addresses) {
                  if (_closed || controller != owner) return;
                  final target = await _connect(address, owner, select: false);
                  if (refreshConnections &&
                      !target.connected &&
                      !target._watching) {
                    unawaited(target.refresh());
                  }
                }
              });
            })()
            .catchError((Object failure) {
              if (!_closed && controller == owner) {
                debugPrint('Host directory unavailable: $failure');
              }
            })
            .whenComplete(() => _peerRefresh = null);
  }

  Future<HostConnection> _connect(
    String address,
    Controller owner, {
    bool select = true,
    bool replaceDisconnected = false,
  }) async {
    if (_closed || controller != owner) {
      throw StateError('controller is closed');
    }
    final decoded = object(jsonDecode(address));
    final id = _addressRouteKey(decoded);
    if (id.isEmpty) throw const FormatException('endpoint has no identity');
    var existing = host(id);
    // Pairing can restore trust after the native directory released a
    // revoked Client. A new native connection must not reuse that handle.
    if (existing != null && replaceDisconnected && existing._nativeInvalid) {
      await _remove(existing, owner, forget: false);
      existing = null;
    }
    if (existing != null && !existing._restored) {
      existing._applyPeerMetadata(decoded);
      if (select) selectHost(id);
      return existing;
    }
    final connection = await owner.connect(address: address);
    if (_closed || controller != owner) {
      try {
        await connection.close();
      } finally {
        connection.dispose();
      }
      throw StateError('controller is closed');
    }
    final registered = host(id);
    if (registered != null && registered._restored) {
      registered
        .._connection = connection
        .._restored = false
        .._applyPeerMetadata(decoded, attached: true)
        .._rememberAddress();
      unawaited(registered.watch());
      if (select) {
        selectHost(id);
      } else {
        _changed();
      }
      return registered;
    }
    if (registered != null) {
      try {
        await connection.close();
      } finally {
        connection.dispose();
      }
      if (select) selectHost(id);
      return registered;
    }
    final connected = HostConnection._(id, address, connection)
      ..cache = cache
      .._prefetchConversations = _persistCache
      .._applyPeerMetadata(decoded)
      .._rememberAddress();
    connected.addListener(_changed);
    _hosts.add(connected);
    unawaited(connected.watch());
    if (select || _selected == null) {
      selectHost(id);
    } else {
      _changed();
    }
    return connected;
  }

  void selectHost(String id) {
    final target = host(id);
    if (target == null || isRemovingHost(target)) return;
    if (_selected == id) {
      if (target._connection != null) unawaited(target.watch());
      return;
    }
    _selectContext(target, null, null);
  }

  void selectProject(String hostId, String? projectId) {
    final target = host(hostId);
    if (target == null || isRemovingHost(target)) return;
    if (projectId != null &&
        projectId.isNotEmpty &&
        !objects(
          target.snapshot['projects'],
        ).any((project) => project['id'] == projectId)) {
      return;
    }
    _selectContext(
      target,
      projectId,
      _selected == hostId && _project == projectId ? _worktree : null,
    );
  }

  void selectWorkspace(String hostId, String worktreeId) {
    final target = host(hostId);
    if (target == null || isRemovingHost(target)) return;
    final tree = objects(
      target.snapshot['worktrees'],
    ).where((tree) => tree['id'] == worktreeId).firstOrNull;
    final project = tree?['project'];
    if (project is! String ||
        !objects(
          target.snapshot['projects'],
        ).any((item) => item['id'] == project)) {
      return;
    }
    _selectContext(target, project, worktreeId);
  }

  void _selectContext(
    HostConnection target,
    String? project,
    String? worktree,
  ) {
    if (target._connection != null) unawaited(target.watch());
    if (_selected == target.id &&
        _project == project &&
        _worktree == worktree) {
      return;
    }
    final changedHost = _selected != target.id;
    _selected = target.id;
    _project = project;
    _worktree = worktree;
    if (changedHost) {
      unawaited(
        _demoPreferences
            ?.setBool(_demoSelectedKey, target.isDemo)
            .catchError(
              (Object failure) =>
                  debugPrint('Host selection preference failed: $failure'),
            ),
      );
    }
    _changed();
  }

  Future<void> removeHost(HostConnection target) {
    final pending = _removals[target];
    if (pending != null) return pending;
    if (host(target.id) != target) return Future.value();
    final owner = controller;
    if (_closed || !ready || owner == null && !target.isDemo) {
      return Future.error(StateError('controller is not ready'));
    }
    final removal = _removals.putIfAbsent(
      target,
      () => _change(owner, () => _remove(target, owner)).whenComplete(() {
        _removals.remove(target);
        _changed();
      }),
    );
    _changed();
    return removal;
  }

  Future<void> _remove(
    HostConnection target,
    Controller? owner, {
    bool forget = true,
  }) async {
    if (host(target.id) != target) return;
    Future<void>? purge;
    if (target.isDemo) {
      await _demoPreferences?.setBool(_demoEnabledKey, false);
      await _demoPreferences?.setBool(_demoSelectedKey, false);
    } else {
      if (forget) await owner!.forget(address: target.address);
      final store = target.cache ?? cache;
      target
        ..cache = null
        .._nativeInvalid = true
        .._clearCachedViews();
      purge = store?.removeScope(target.cacheScope);
    }
    if (_closed || controller != owner || host(target.id) != target) {
      await purge;
      return;
    }
    if (!target.routed) {
      for (final child in List.of(_hosts)) {
        if (child.routed && child.entryId == target.nodeId) {
          await _remove(child, owner, forget: false);
        }
      }
    }
    target.removeListener(_changed);
    _hosts.remove(target);
    if (_selected == target.id) {
      _selected = null;
      final next = _hosts.where((host) => !isRemovingHost(host)).firstOrNull;
      if (next != null) selectHost(next.id);
    }
    _changed();
    try {
      await target.close();
    } catch (failure) {
      // The saved pairing is already removed even if cleanup fails.
      debugPrint('Removed host cleanup failed: $failure');
    } finally {
      target.dispose();
    }
    await purge;
    if (target.isDemo && _hosts.isEmpty && await _savedPeers(profilePath)) {
      try {
        await _ensureController();
      } catch (failure) {
        if (!_closed) error = failure;
      }
      _changed();
    }
  }

  bool _away = false;

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.paused ||
        state == AppLifecycleState.hidden) {
      _away = true;
      for (final host in _hosts) {
        host.saveView();
      }
      unawaited(cache?.flush());
      return;
    }
    final owner = controller;
    if (!_closed && state == AppLifecycleState.resumed && owner != null) {
      final returned = _away;
      _away = false;
      unawaited(
        owner
            .networkChanged()
            .catchError((Object failure) {
              if (!_closed && controller == owner) {
                error = failure;
                _changed();
              }
            })
            .whenComplete(() {
              unawaited(refreshHosts());
              // Views can be stale after a long background period.
              if (!returned || _closed || controller != owner) return;
              for (final host in List.of(_hosts)) {
                unawaited(host.refresh());
              }
            }),
      );
    }
  }

  void _changed() {
    if (selectedHost == null ||
        _project != null &&
            _project!.isNotEmpty &&
            !objects(
              selectedHost?.snapshot['projects'],
            ).any((project) => project['id'] == _project)) {
      _project = null;
      _worktree = null;
    }
    background.update(
      hasHosts: !_closed && ready && _hosts.any((host) => !host.isDemo),
    );
    final nextStartupError = !ready ? error : null;
    if (startupError.value != nextStartupError) {
      startupError.value = nextStartupError;
    }
    if (!_closed) notifyListeners();
  }

  Future<void> close() async {
    if (_closed) return;
    _closed = true;
    WidgetsBinding.instance.removeObserver(this);
    ready = false;
    await background.close();
    for (final host in _hosts) {
      host.saveView();
    }
    await _release();
    await cache?.close();
  }

  Future<void> _release() async {
    _peerPoll?.cancel();
    _peerPoll = null;
    final hosts = List<HostConnection>.of(_hosts);
    _hosts.clear();
    _selected = null;
    for (final host in hosts) {
      host.removeListener(_changed);
    }
    final opened = controller;
    controller = null;
    await Future.wait([
      for (final host in hosts)
        (() async {
          try {
            await host.close();
          } finally {
            host.dispose();
          }
        })(),
      if (opened != null)
        (() async {
          try {
            await opened.close();
          } finally {
            opened.dispose();
          }
        })(),
    ]).then<void>(
      (_) {},
      onError: (Object failure) {
        if (!_closed) error ??= failure;
      },
    );
  }

  @override
  void dispose() {
    unawaited(close());
    background.dispose();
    startupError.dispose();
    super.dispose();
  }
}

class SessionScope extends InheritedNotifier<AppSession> {
  const SessionScope({
    super.key,
    required AppSession session,
    required super.child,
  }) : super(notifier: session);
}

class HostConnection extends ChangeNotifier {
  HostConnection._(this.id, this.address, this._connection)
    : _batchPreviews = true,
      _prefetchConversations = false,
      _prefetchDelay = _defaultPrefetchDelay;

  @visibleForTesting
  // Public test arguments keep widget fixtures independent of native handles.
  HostConnection.test({
    required this.id,
    required String this._label,
    this.snapshot = const {},
    this.childTargets = const {},
    this.connected = true,
    CommandHandler? command,
    this.sessionLanes = const {},
    this._connection,
    this.address = '',
    Map<String, dynamic> metadata = const {},
    this._batchPreviews = false,
    this._prefetchConversations = false,
    this._prefetchDelay = _defaultPrefetchDelay,
  }) : _handler = command {
    _applyPeerMetadata(metadata);
  }

  PortMappings? _ports;
  PortMappings get ports => _ports ??= PortMappings(() => connection);

  final String id;
  final String address;
  String get nodeId => id.split('/').last;
  String get entryId => id.split('/').first;
  bool get routed => entryId != nodeId;
  Connection? _connection;

  /// Listed from the cache before its saved peer reconnected.
  bool _restored = false;

  /// The data layer this host's views and previews are kept in.
  QueryCache? cache;
  String get cacheScope => hostCacheScope(id);
  bool get isDemo => _connection is DemoConnection;
  CommandHandler? _handler;
  Connection get connection =>
      _connection ?? (throw StateError('test connection has no native handle'));
  bool get hasConnection => _connection != null && !_closed;
  String? _label;
  String _directoryName = '';
  bool _sourceUnavailable = false;
  String _sourceFaultCode = '';
  bool _nativeInvalid = false;
  Map<String, dynamic> _directorySnapshot = {};
  num _directoryRevision = 0;
  bool direct = true;
  List<String> sources = const [];
  String get label =>
      _label ??
      (_directoryName.isNotEmpty
          ? _directoryName
          : (id.length > 12 ? id.substring(0, 12) : id));

  void _applyPeerMetadata(
    Map<String, dynamic> address, {
    bool attached = false,
  }) {
    final relationship = object(address['relationship']);
    final nextDirect = relationship.isEmpty || relationship['direct'] == true;
    final rawSources = relationship['sources'];
    final nextSources = rawSources is List
        ? (rawSources.whereType<String>().toList()..sort())
        : sources;
    final name = text(relationship['name'], _directoryName);
    final sourceFault = object(address['source_fault']);
    final directory = object(address['resource_source']);
    final directoryChanged =
        directory.isNotEmpty &&
        (_directorySnapshot.isEmpty ||
            _directoryRevision != number(directory['revision']));
    if (directory.isNotEmpty) {
      _directorySnapshot = {
        'projects': objects(directory['projects']),
        'worktrees': objects(directory['worktrees']),
      };
      _directoryRevision = number(directory['revision']);
    }
    final unavailable = sourceFault.isNotEmpty;
    final changed =
        directoryChanged ||
        direct != nextDirect ||
        sources.join('\u0000') != nextSources.join('\u0000') ||
        _directoryName != name ||
        _sourceUnavailable != unavailable ||
        _sourceFaultCode != text(sourceFault['code']);
    _sourceUnavailable = unavailable;
    _sourceFaultCode = text(sourceFault['code']);
    if (unavailable) {
      connected = false;
      error = sourceFault;
      if (_accessEnded(_sourceFaultCode)) _loseAccess();
    }
    direct = nextDirect;
    sources = List.unmodifiable(nextSources);
    _directoryName = name;
    _applyDirectorySnapshot();
    if ((changed || attached) && !_closed) notifyListeners();
  }

  void _applyDirectorySnapshot() {
    if (_directorySnapshot.isNotEmpty &&
        number(snapshot['cursor']) <= _directoryRevision) {
      snapshot = {...snapshot, ..._directorySnapshot};
    }
  }

  String originDescription(
    Translator translate,
    Iterable<HostConnection> hosts,
  ) {
    if (isDemo) return '';
    if (direct || sources.isEmpty) return translate('hostOriginDirect');
    final names = sources
        .map((source) {
          final known = hosts
              .where((host) => host.nodeId == source && !host.routed)
              .firstOrNull;
          return known?.label ??
              (source.length > 12 ? source.substring(0, 12) : source);
        })
        .join(', ');
    return translate('hostOriginSource').replaceAll('{name}', names);
  }

  Map<String, dynamic> snapshot = {};

  bool ownsCredential(Object? credential) {
    final owner = object(credential)['node'];
    return owner == null || nodeIdHex(owner) == nodeId;
  }

  List<Map<String, dynamic>> get executableProviders => [
    for (final provider in objects(snapshot['providers']))
      if (provider['enabled'] == true && ownsCredential(provider['credential']))
        provider,
  ];

  /// Each session's lane from the Client, children included, which the list
  /// filters out but whose activity its parents' lanes reflect.
  Map<String, String> sessionLanes = const {};

  Map<String, dynamic> info = {};
  List<Map<String, dynamic>> notifications = [];
  Map<String, dynamic> childTargets = {};
  bool connected = false;
  final ValueNotifier<Map<String, dynamic>> transportListenable =
      ValueNotifier<Map<String, dynamic>>(const {});
  Map<String, dynamic> get transport => transportListenable.value;
  set transport(Map<String, dynamic> value) {
    if (!mapEquals(transportListenable.value, value)) {
      transportListenable.value = value;
    }
  }
  Object? error;
  Updates? _updates;
  bool _closed = false;
  bool _watching = false;
  bool _restarting = false;
  bool _seededNative = false;
  Completer<void>? _fresh;
  final bool _batchPreviews;
  bool _readActivityUnsupported = false;
  bool _prefetchConversations;
  final Duration _prefetchDelay;

  static const _defaultPrefetchDelay = Duration(milliseconds: 1500);
  static const _previewSaveDelay = Duration(milliseconds: 300);
  static const _previewBatchWindow = Duration(milliseconds: 35);
  static const _maxPreviewBatchSize = 24;
  static const _maxPreviewFallbacks = 3;
  static const _maxPrefetchSessions = 3;
  static const _prefetchTimeout = Duration(seconds: 5);

  /// Whether this host should batch session previews via `read_activity`.
  bool get supportsBatchPreviews =>
      _batchPreviews && !isDemo && !_readActivityUnsupported;

  /// Whether fallback `read_conversation` preview reads should be throttled.
  bool get usesPreviewFallbackLimit => _batchPreviews && !isDemo;

  /// Resubscribes for a fresh snapshot; the platform may stall the update
  /// stream while the app is in the background. Completes on the first view.
  Future<void> refresh() async {
    if (_closed || _connection == null) return;
    final fresh = _fresh ??= Completer<void>();
    final updates = _updates;
    if (updates != null) {
      _restarting = true;
      unawaited(updates.close());
    } else if (!_watching) {
      unawaited(watch());
    }
    await fresh.future.timeout(const Duration(seconds: 10), onTimeout: () {});
  }

  void _settle() {
    final fresh = _fresh;
    _fresh = null;
    if (fresh != null && !fresh.isCompleted) fresh.complete();
  }

  /// Applies a Client host view. A cached one shows its catalog but never
  /// claims a connection, a route or a fault the live observation has not seen.
  void _applyView(Map<String, dynamic> view, {required bool live}) {
    connected = live && view['connected'] == true && !_sourceUnavailable;
    transport = connected ? object(view['connection']) : {};
    error = live ? view['error'] ?? (_sourceUnavailable ? error : null) : null;
    notifications = live ? objects(view['notifications']) : [];
    if (view['snapshot_unchanged'] == true && snapshot.isNotEmpty) return;
    // A Client that has not reached the Node yet reports no snapshot; the
    // catalog last seen stays listed, as offline, until one arrives.
    if (view['snapshot'] == null && snapshot.isNotEmpty) return;
    snapshot = object(view['snapshot']);
    childTargets = object(view['child_targets']);
    sessionLanes = Map.unmodifiable(
      object(view['session_lanes']).map((id, lane) => MapEntry(id, text(lane))),
    );
  }

  // Kept static so the isolate closure captures only the raw JSON payload.
  static Future<Map<String, dynamic>> _decodeView(String raw) =>
      raw.length < 32 * 1024
      ? Future.sync(() => object(jsonDecode(raw)))
      : Isolate.run(() => object(jsonDecode(raw)));

  // A busy host sends views many times a second and each holds the whole
  // catalog, so the stored copy follows at most every [_viewSaveInterval]
  // and when the app leaves the foreground.
  static const _viewSaveInterval = Duration(seconds: 30);
  DateTime? _viewSaved;
  (Map<String, dynamic>, String)? _unsavedView;

  void _keepView(Map<String, dynamic> view, String raw) {
    final now = DateTime.now();
    final saved = _viewSaved;
    if (saved == null || now.difference(saved) >= _viewSaveInterval) {
      _viewSaved = now;
      _unsavedView = null;
      cache?.put('${cacheScope}view', view, raw: raw);
    } else {
      _unsavedView = (view, raw);
      cache?.put('${cacheScope}view', view, size: raw.length);
    }
  }

  /// Stores the newest confirmed view now, for example before suspension.
  void saveView() {
    if (_closed) return;
    _flushPreviews();
    final unsaved = _unsavedView;
    if (unsaved == null) return;
    _unsavedView = null;
    _viewSaved = DateTime.now();
    cache?.put('${cacheScope}view', unsaved.$1, raw: unsaved.$2);
  }

  void _rememberAddress() {
    if (!isDemo && !_nativeInvalid) {
      cache?.put('${cacheScope}address', address, raw: address);
    }
  }

  final _previews = <String, List<String>>{};
  Timer? _previewSaveTimer;
  bool _previewsDirty = false;

  final _pendingPreviews = <String, List<Completer<String?>>>{};
  Timer? _previewBatchTimer;
  int _activePreviewFallbacks = 0;
  final _previewFallbackWaiters = <Completer<void>>[];

  Timer? _prefetchTimer;
  int _prefetchGeneration = 0;
  bool _prefetchRunning = false;
  ConversationUpdates? _prefetchUpdates;
  final _prefetchedStamps = <String, String>{};

  void _clearCachedViews() {
    _viewSaved = null;
    _unsavedView = null;
    _previewSaveTimer?.cancel();
    _previewSaveTimer = null;
    _previewsDirty = false;
    _previews.clear();
    _prefetchedStamps.clear();
    _cancelPrefetch();
  }

  static bool _accessEnded(String code) =>
      const {'permission_denied', 'not_found', 'expired'}.contains(code);

  void _loseAccess() {
    _nativeInvalid = true;
    connected = false;
    transport = {};
    _directorySnapshot = {};
    snapshot = {};
    sessionLanes = const {};
    notifications = [];
    childTargets = {};
    _clearCachedViews();
    unawaited(cache?.removeScope(cacheScope));
  }

  /// The last message preview read for [session] and the activity stamp it
  /// was read at, kept so a list renders before its rows refresh.
  ({String stamp, String text})? preview(String session) {
    final value = _previews[session];
    return value == null ? null : (stamp: value[0], text: value[1]);
  }

  void keepPreview(String session, String stamp, String text) {
    if (_closed || _nativeInvalid) return;
    final current = _previews[session];
    if (current != null && current[0] == stamp && current[1] == text) return;
    _previews[session] = [stamp, text];
    if (!isDemo && cache != null) {
      unawaited(cache?.index(cacheScope, session, 'preview', [text]));
      cache?.put('${cacheScope}previews', _previews);
      _previewsDirty = true;
      _previewSaveTimer ??= Timer(_previewSaveDelay, _flushPreviews);
    }
  }

  void _flushPreviews() {
    _previewSaveTimer?.cancel();
    _previewSaveTimer = null;
    if (!_previewsDirty || _closed || _nativeInvalid || isDemo) return;
    _previewsDirty = false;
    final snapshot = Map<String, List<String>>.of(_previews);
    cache?.put('${cacheScope}previews', snapshot, raw: jsonEncode(snapshot));
  }

  /// Requests a session preview through a coalesced `read_activity` batch.
  ///
  /// Returns `null` when the session has no assistant text preview or when the
  /// Node does not support `read_activity`, signaling the caller to fall back
  /// to `read_conversation`.
  Future<String?> fetchSessionPreview(String sessionId) {
    if (_closed) return Future.error(StateError('connection is closed'));
    if (!supportsBatchPreviews) return Future.value(null);
    final completer = Completer<String?>();
    (_pendingPreviews[sessionId] ??= []).add(completer);
    if (_pendingPreviews.length >= _maxPreviewBatchSize) {
      _previewBatchTimer?.cancel();
      _previewBatchTimer = null;
      unawaited(_flushPreviewBatch());
    } else {
      _previewBatchTimer ??= Timer(_previewBatchWindow, () {
        _previewBatchTimer = null;
        unawaited(_flushPreviewBatch());
      });
    }
    return completer.future;
  }

  Future<void> _flushPreviewBatch() async {
    if (_pendingPreviews.isEmpty) return;
    final batch = <String, List<Completer<String?>>>{};
    final keys = _pendingPreviews.keys.take(_maxPreviewBatchSize).toList();
    for (final key in keys) {
      batch[key] = _pendingPreviews.remove(key)!;
    }
    if (_pendingPreviews.isNotEmpty) {
      _previewBatchTimer ??= Timer(_previewBatchWindow, () {
        _previewBatchTimer = null;
        unawaited(_flushPreviewBatch());
      });
    }
    if (_closed) {
      final error = StateError('connection is closed');
      for (final list in batch.values) {
        for (final completer in list) {
          if (!completer.isCompleted) completer.completeError(error);
        }
      }
      return;
    }
    if (!supportsBatchPreviews) {
      for (final list in batch.values) {
        for (final completer in list) {
          if (!completer.isCompleted) completer.complete(null);
        }
      }
      return;
    }
    try {
      final result = await command('read_activity', {'sessions': keys});
      final found = <String, String?>{};
      for (final item in objects(result['data'])) {
        final id = text(item['session']);
        final value = text(item['text']);
        if (id.isNotEmpty) {
          found[id] = value.trim().isEmpty ? null : value;
        }
      }
      for (final MapEntry(:key, :value) in batch.entries) {
        final previewText = found[key];
        for (final completer in value) {
          if (!completer.isCompleted) completer.complete(previewText);
        }
      }
    } on CommandFailure catch (failure) {
      if (failure.code == 'not_configured' ||
          failure.code == 'invalid_request') {
        _readActivityUnsupported = true;
        for (final list in batch.values) {
          for (final completer in list) {
            if (!completer.isCompleted) completer.complete(null);
          }
        }
      } else if (failure.code == 'not_found') {
        for (final list in batch.values) {
          for (final completer in list) {
            if (!completer.isCompleted) completer.complete(null);
          }
        }
      } else {
        for (final list in batch.values) {
          for (final completer in list) {
            if (!completer.isCompleted) completer.completeError(failure);
          }
        }
      }
    } catch (error) {
      for (final list in batch.values) {
        for (final completer in list) {
          if (!completer.isCompleted) completer.completeError(error);
        }
      }
    }
  }

  /// Bounds concurrent fallback `read_conversation` preview fetches.
  Future<T> withPreviewFallbackSlot<T>(Future<T> Function() action) async {
    if (!usesPreviewFallbackLimit) return action();
    while (_activePreviewFallbacks >= _maxPreviewFallbacks) {
      if (_closed) throw StateError('connection is closed');
      final gate = Completer<void>();
      _previewFallbackWaiters.add(gate);
      await gate.future;
      if (_closed) throw StateError('connection is closed');
    }
    _activePreviewFallbacks++;
    try {
      return await action();
    } finally {
      _activePreviewFallbacks--;
      if (_previewFallbackWaiters.isNotEmpty) {
        _previewFallbackWaiters.removeAt(0).complete();
      }
    }
  }

  void _schedulePrefetch() {
    if (!_prefetchConversations ||
        _closed ||
        _nativeInvalid ||
        !connected ||
        isDemo ||
        cache == null ||
        _connection == null) {
      return;
    }
    if (_prefetchRunning || _prefetchTimer != null) return;
    final generation = _prefetchGeneration;
    _prefetchTimer = Timer(_prefetchDelay, () {
      _prefetchTimer = null;
      unawaited(_runPrefetch(generation));
    });
  }

  void _cancelPrefetch() {
    _prefetchGeneration++;
    _prefetchTimer?.cancel();
    _prefetchTimer = null;
    final updates = _prefetchUpdates;
    _prefetchUpdates = null;
    if (updates != null) unawaited(updates.close());
  }

  static String _sessionCommittedStamp(Map<String, dynamic> session) {
    final activity = object(session['activity']);
    final run = object(activity['run']);
    return jsonEncode([
      run['turn'],
      run['sequence'],
      run['revision'],
      run['status'],
      run['finished_ms'],
      activity['waiting'],
      activity['queued'],
    ]);
  }

  static int _sessionRecencyMs(Map<String, dynamic> session) {
    final activity = object(session['activity']);
    final run = object(activity['run']);
    final value =
        run['finished_ms'] ??
        run['started_ms'] ??
        session['updated_at_ms'] ??
        session['created_at_ms'];
    return value is num ? value.toInt() : 0;
  }

  Future<void> _runPrefetch(int generation) async {
    if (_prefetchRunning ||
        generation != _prefetchGeneration ||
        _closed ||
        _nativeInvalid ||
        !connected ||
        isDemo ||
        cache == null ||
        _connection == null) {
      return;
    }
    _prefetchRunning = true;
    try {
      final store = cache;
      final conn = _connection;
      if (store == null || conn == null) return;
      final candidates =
          <({String id, bool unread, int recency, String stamp})>[];
      for (final session in objects(snapshot['sessions'])) {
        if (session['archived'] == true || session['delegation'] != null) {
          continue;
        }
        final id = text(session['id']);
        if (id.isEmpty) continue;
        final activity = object(session['activity']);
        final unread = object(activity['attention'])['unread'] == true;
        candidates.add((
          id: id,
          unread: unread,
          recency: _sessionRecencyMs(session),
          stamp: _sessionCommittedStamp(session),
        ));
      }
      candidates.sort((a, b) {
        if (a.unread != b.unread) return a.unread ? -1 : 1;
        return b.recency.compareTo(a.recency);
      });
      final top = candidates.take(_maxPrefetchSessions).toList();
      for (final candidate in top) {
        if (_closed ||
            _nativeInvalid ||
            !connected ||
            generation != _prefetchGeneration) {
          return;
        }
        if (_prefetchedStamps[candidate.id] == candidate.stamp) continue;
        final key = '${cacheScope}conversation/${candidate.id}';
        if (!_prefetchedStamps.containsKey(candidate.id) &&
            store.peek<Object>(key) != null) {
          _prefetchedStamps[candidate.id] = candidate.stamp;
          continue;
        }
        ConversationUpdates? updates;
        try {
          updates = await conn.watchConversation(
            session: candidate.id,
            referenceRows: true,
            recent: true,
          );
          if (_closed ||
              _nativeInvalid ||
              !connected ||
              generation != _prefetchGeneration) {
            return;
          }
          _prefetchUpdates = updates;
          for (var attempt = 0; attempt < 4; attempt++) {
            final raw = await updates.next().timeout(_prefetchTimeout);
            if (_closed ||
                _nativeInvalid ||
                !connected ||
                generation != _prefetchGeneration) {
              return;
            }
            final view = await _decodeView(raw);
            if (_closed || generation != _prefetchGeneration) return;
            if (view['connected'] == true &&
                object(view['snapshot']).isNotEmpty) {
              store.putRaw(key, raw);
              _prefetchedStamps[candidate.id] = candidate.stamp;
              break;
            }
          }
        } catch (_) {
          // Best-effort silent prefetch; never surface errors to the UI.
        } finally {
          if (updates != null) {
            if (identical(_prefetchUpdates, updates)) _prefetchUpdates = null;
            try {
              await updates.close();
            } catch (_) {
            } finally {
              updates.dispose();
            }
          }
        }
      }
    } finally {
      _prefetchRunning = false;
    }
  }

  Future<void> _restorePreviews() async {
    final stored = await cache?.read('${cacheScope}previews', jsonObject);
    if (stored == null || _closed || _nativeInvalid) return;
    var changed = false;
    for (final MapEntry(:key, :value) in stored.entries) {
      if (value is List &&
          value.length == 2 &&
          value.every((part) => part is String) &&
          !_previews.containsKey(key)) {
        _previews[key] = value.cast<String>();
        changed = true;
      }
    }
    if (changed) notifyListeners();
  }

  Future<void> watch() async {
    if (_closed || _watching || _restored) return;
    _watching = true;
    Updates? owned;
    Object? observedError;
    try {
      if (!_seededNative &&
          !isDemo &&
          snapshot.isNotEmpty &&
          number(snapshot['cursor']) > 0) {
        _seededNative = true;
        await connection.seedSnapshot(snapshot);
        if (_closed) return;
      }
      final updates = await connection.watch();
      if (_closed) {
        try {
          await updates.close();
        } finally {
          updates.dispose();
        }
        return;
      }
      owned = updates;
      _updates = updates;
      final watchClock = Stopwatch()..start();
      var loggedFirst = false;
      while (!_closed) {
        final raw = await updates.next();
        final view = raw.length < 32 * 1024
            ? object(jsonDecode(raw))
            : await _decodeView(raw);
        if (_closed) break;
        final wasConnected = connected;
        final prevSnapshot = snapshot;
        final prevChildTargets = childTargets;
        final prevSessionLanes = sessionLanes;
        final prevError = error;
        final prevNotifications = notificationsSignature(notifications);
        _applyView(view, live: true);
        if (!loggedFirst) {
          loggedFirst = true;
          debugPrint(
            'Sailry connect($id): firstView ${watchClock.elapsedMilliseconds}ms connected=$connected error=${view['error']}',
          );
        } else if (!wasConnected && connected) {
          debugPrint(
            'Sailry connect($id): connected at ${watchClock.elapsedMilliseconds}ms route=${transport['route']}',
          );
        }
        final fault = view['error'];
        observedError = fault is Map ? fault : null;
        final code = text(object(fault)['code'], _sourceFaultCode);
        if (_accessEnded(code)) {
          _loseAccess();
        } else {
          // Directory updates merge when they arrive. Preserve snapshot identity
          // for telemetry-only views so they stay on transportListenable.
          if (!identical(prevSnapshot, snapshot)) _applyDirectorySnapshot();
          // Only a confirmed view is worth showing at the next start.
          if (connected &&
              !isDemo &&
              view['snapshot_unchanged'] != true &&
              view['snapshot'] != null) {
            if (_nativeInvalid) {
              _nativeInvalid = false;
              _rememberAddress();
            }
            _keepView(view, raw);
            _schedulePrefetch();
          } else if (!connected) {
            _cancelPrefetch();
          }
        }
        // 3-second RTT probes emit snapshot_unchanged views where only
        // transport telemetry changed; keep those scoped to transportListenable
        // instead of broadcasting across AppSession and every mounted tab.
        final stateChanged =
            connected != wasConnected ||
            !identical(snapshot, prevSnapshot) ||
            !identical(childTargets, prevChildTargets) ||
            !identical(sessionLanes, prevSessionLanes) ||
            !_sameHostError(error, prevError) ||
            notificationsSignature(notifications) != prevNotifications;
        if (stateChanged) notifyListeners();
        _settle();
        if (connected && info.isEmpty) unawaited(inspect());
      }
    } catch (failure) {
      if (!_closed && !_restarting) {
        if (failure is BridgeFailure) {
          if (_accessEnded(failure.code)) _loseAccess();
          if (failure.code == 'cancelled') _nativeInvalid = true;
        }
        connected = false;
        transport = {};
        error = failure.toString() == 'channel closed' && observedError != null
            ? observedError
            : failure;
        notifyListeners();
      }
    } finally {
      _watching = false;
      if (owned != null && identical(_updates, owned)) {
        _updates = null;
        try {
          await owned.close();
        } finally {
          owned.dispose();
        }
      }
      if (_restarting) {
        _restarting = false;
        if (!_closed) unawaited(watch());
      } else {
        _settle();
      }
    }
  }

  bool _inspecting = false;
  Future<void> inspect() async {
    if (_inspecting) return;
    _inspecting = true;
    try {
      final response = await command('inspect_host');
      if (_closed) return;
      info = object(response['data']);
      final name = text(info['name']);
      if (name.isNotEmpty) _label = name;
      notifyListeners();
    } catch (failure) {
      if (!_closed) error = failure;
    } finally {
      _inspecting = false;
    }
  }

  Future<Map<String, dynamic>> command(
    String kind, [
    Map<String, dynamic>? data,
    ValueChanged<String>? onPrepared,
    ValueChanged<TaskAdmission>? onAdmission,
  ]) async {
    if (_closed) throw StateError('connection is closed');
    if (!connected && kind != 'inspect_host') {
      throw CommandFailure('unavailable');
    }
    if (_handler != null) return _handler!(kind, data);
    final command = jsonEncode({'kind': kind, 'data': ?data});
    final String request;
    if (onAdmission != null && !isDemo) {
      final admission = await connection.prepareTask(command: command);
      request = admission.request;
      onAdmission(admission);
    } else {
      request = await connection.prepare(command: command);
    }
    onPrepared?.call(request);
    return execute(request);
  }

  /// Invokes a native Node module action via the generic `call_native_module`
  /// command and returns its decoded JSON output object.
  Future<Map<String, dynamic>> callModule(
    String module,
    String action, {
    String? projectId,
    bool profileScope = true,
    bool readOnly = false,
    Map<String, dynamic> input = const {},
    ValueChanged<String>? onPrepared,
  }) async {
    final result = await command(
      'call_native_module',
      {
        'module': module,
        'action': action,
        if (projectId != null && projectId.isNotEmpty)
          'project_id': projectId
        else if (profileScope)
          'scope': 'profile',
        if (readOnly) 'read_only': true,
        'input': input,
      },
      onPrepared,
    );
    final output = object(result['data'])['output'];
    if (result['kind'] != 'native_module_result' || output is! Map) {
      throw const CommandFailure('outcome_unknown');
    }
    return object(output);
  }

  /// Sends [request] once. A result that was not observed is looked up on
  /// the Node; no write is replayed automatically.
  Future<Map<String, dynamic>> execute(String request) =>
      _outcome(request, () => connection.execute(request: request));

  /// Asks the Node what became of a retained [request] without sending it
  /// again: its stored result, its stored failure, a [CommandFailure.released]
  /// failure when it was never applied or can never be confirmed, or
  /// `outcome_unknown` while it still runs or the Node cannot be asked.
  Future<Map<String, dynamic>> check(String request) =>
      _outcome(request, () => connection.resolve(request: request));

  Future<Map<String, dynamic>> _outcome(
    String request,
    Future<String> Function() send,
  ) async {
    if (_closed) throw StateError('connection is closed');
    Map<String, dynamic> result;
    try {
      result = object(jsonDecode(await send()));
    } on BridgeFailure catch (failure) {
      throw CommandFailure(
        failure.code,
        detail: failure.message,
        request: request,
      );
    } catch (_) {
      throw CommandFailure('outcome_unknown', request: request);
    }
    if (result.containsKey('Err')) {
      final fault = object(result['Err']);
      throw CommandFailure(
        text(fault['code'], 'internal'),
        detail: text(fault['message']),
        details: object(fault['details']),
        request: request,
        released: result['released'] == true,
      );
    }
    if (!result.containsKey('Ok')) {
      throw CommandFailure('outcome_unknown', request: request);
    }
    return object(result['Ok']);
  }

  Future<void> close() async {
    if (_closed) return;
    _flushPreviews();
    _closed = true;
    _previewSaveTimer?.cancel();
    _previewSaveTimer = null;
    _previewBatchTimer?.cancel();
    _previewBatchTimer = null;
    if (_pendingPreviews.isNotEmpty) {
      for (final list in _pendingPreviews.values) {
        for (final completer in list) {
          if (!completer.isCompleted) completer.complete(null);
        }
      }
      _pendingPreviews.clear();
    }
    if (_previewFallbackWaiters.isNotEmpty) {
      for (final gate in _previewFallbackWaiters) {
        if (!gate.isCompleted) gate.complete();
      }
      _previewFallbackWaiters.clear();
    }
    _cancelPrefetch();
    connected = false;
    transport = {};
    notifyListeners();
    _settle();
    final updates = _updates;
    _updates = null;
    try {
      try {
        await updates?.close();
      } finally {
        updates?.dispose();
      }
    } finally {
      try {
        await _ports?.close();
      } finally {
        _ports?.dispose();
        try {
          await _connection?.close();
        } finally {
          _connection?.dispose();
        }
      }
    }
  }

  static bool _sameHostError(Object? a, Object? b) {
    if (identical(a, b)) return true;
    if (a is Map && b is Map) {
      return text(a['code']) == text(b['code']) &&
          text(a['message']) == text(b['message']);
    }
    return a == b;
  }

  @override
  void dispose() {
    _flushPreviews();
    _previewSaveTimer?.cancel();
    _previewSaveTimer = null;
    _previewBatchTimer?.cancel();
    _previewBatchTimer = null;
    _cancelPrefetch();
    transportListenable.dispose();
    super.dispose();
  }
}

/// Localization key naming the side to update after a protocol mismatch.
/// Accepts a [CommandFailure] or a serialized fault from a Client view.
String? versionMismatchKey(Object? failure) {
  final details = failure is CommandFailure
      ? failure.details
      : failure is Map
      ? failure['details']
      : null;
  if (details is! Map || details['kind'] != 'version_mismatch') return null;
  return details['update_host'] == true
      ? 'hostUpdateRequired'
      : 'appUpdateRequired';
}

class CommandFailure implements Exception {
  const CommandFailure(
    this.code, {
    this.detail = '',
    this.details = const {},
    this.request,
    this.released = false,
  });
  final String code;
  final String detail;
  // Structured fault details from the shared protocol, such as version_mismatch.
  final Map<String, dynamic> details;
  // Retained only in memory, never logged, rendered or persisted in a UI cache.
  final String? request;
  // No further inspection is needed: the Node reported a terminal failure,
  // the request never arrived, or its result can never be confirmed.
  // The request is dropped; the next attempt is a new one.
  final bool released;

  /// The result is still to be learned: keep [request] and check it later.
  bool get retained =>
      code == 'outcome_unknown' && request != null && !released;

  // Transport, cancellation and pairing failures do not resolve an older send.
  bool get rejected =>
      released ||
      switch (code) {
        'invalid_request' ||
        'revision_conflict' ||
        'conflict' ||
        'not_found' ||
        'not_configured' => true,
        _ => false,
      };
  @override
  String toString() => 'Command failed: $code';
}

/// Prefix of every host entry in the query cache.
const hostCachePrefix = 'host:';

/// The query cache scope holding one host's views, previews and transcripts.
/// Host IDs contain `/` for routed hosts, so the ID is escaped to keep a
/// routed host's scope apart from its entry Node's.
String hostCacheScope(String id) =>
    '$hostCachePrefix${Uri.encodeComponent(id)}/';

String? hostIdFromScope(String scope) {
  if (!scope.startsWith(hostCachePrefix) || !scope.endsWith('/')) return null;
  final encoded = scope.substring(hostCachePrefix.length, scope.length - 1);
  if (encoded.isEmpty || encoded.contains('/')) return null;
  try {
    return Uri.decodeComponent(encoded);
  } on ArgumentError {
    return null;
  }
}
