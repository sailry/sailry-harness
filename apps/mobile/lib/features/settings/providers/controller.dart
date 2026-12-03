import 'dart:async';
import 'dart:convert';

import 'package:flutter/foundation.dart';

import '../../../runtime/json.dart';
import '../../../runtime/query_cache.dart';
import '../../../runtime/session.dart' show HostConnection;
import 'api.dart' as provider_api;
import 'rules.dart';

List<Json> _decodeJsonList(String raw) {
  final decoded = jsonDecode(raw);
  if (decoded is! List) {
    throw const FormatException('cached list entry is not a list');
  }
  return objects(decoded);
}

/// One provider being edited on its execution Node. Saves are serialized and
/// replace the local copy with the Node's revision.
class ProviderController extends ChangeNotifier {
  ProviderController(this.host, Json provider) : _provider = provider;

  final HostConnection host;
  Json _provider;
  bool _busy = false;
  bool _disposed = false;

  Json get provider => _provider;
  bool get busy => _busy;
  String get id => text(_provider['id']);
  int get revision => number(_provider['revision']).toInt();

  @override
  void dispose() {
    _disposed = true;
    super.dispose();
  }

  static final _refreshingPresets = <String>{};

  String get _presetsCacheKey => '${host.cacheScope}settings/channel_presets';

  /// Endpoint editing follows this Node's effective preset route. Listing the
  /// directory uses its local declarations and cached partners only.
  Future<bool> editableEndpoint() async {
    final known = provider_api.editableEndpoint(_provider, const []);
    if (known != null) return known;
    final cache = host.cache;
    if (cache != null && !host.isDemo) {
      final key = _presetsCacheKey;
      final cached =
          cache.peek<List<Json>>(key) ?? await cache.read(key, _decodeJsonList);
      if (cached != null) {
        unawaited(_refreshChannelPresets(host, key));
        return provider_api.editableEndpoint(_provider, cached) ?? false;
      }
    }
    final entries = await _fetchChannelPresets(host);
    if (cache != null && !host.isDemo) {
      cache.put(_presetsCacheKey, entries, raw: jsonEncode(entries));
    }
    return provider_api.editableEndpoint(_provider, entries) ?? false;
  }

  static Future<List<Json>> _fetchChannelPresets(HostConnection host) async {
    final output = await host.command('list_channel_presets', {
      'refresh_partners': false,
    });
    return objects(object(output['data'])['entries']);
  }

  static Future<void> _refreshChannelPresets(
    HostConnection host,
    String key,
  ) async {
    if (!_refreshingPresets.add(key)) return;
    try {
      final entries = await _fetchChannelPresets(host);
      host.cache?.put(key, entries, raw: jsonEncode(entries));
    } catch (_) {
      // Background SWR refresh; cached entries remain valid on transient error.
    } finally {
      _refreshingPresets.remove(key);
    }
  }

  /// Lists providers; Desktop-created presets and logins are included.
  static Future<List<Json>> list(HostConnection host) async =>
      objects((await host.command('list_providers'))['data']);

  /// Saves a new API-key provider and returns the Node's copy.
  static Future<Json> create(
    HostConnection host,
    Json provider, {
    String? secret,
  }) async => object(
    (await host.command(
      'save_provider',
      saveRequest(provider, secret: secret),
    ))['data'],
  );

  /// Saves an edited copy of [provider]. Returns false when another save is
  /// still running; failures are rethrown for the caller to report.
  Future<bool> save(Json next, {String? secret}) => _run(() async {
    final output = await host.command(
      'save_provider',
      saveRequest({...next, 'revision': revision}, secret: secret),
    );
    _provider = object(output['data']);
  });

  /// Reads the stored API key for display only; callers must not keep it.
  Future<String> readKey() async => text(
    (await host.command('read_provider_key', {
      'provider': id,
      'expected_revision': revision,
    }))['data'],
  );

  Future<bool> remove() => _run(
    () => host.command('remove_provider', {
      'provider': id,
      'expected_revision': revision,
    }),
  );

  /// Models reported by the saved provider revision.
  Future<List<Json>> discover() async {
    final output = await host.command('discover_models', {
      'kind': 'saved',
      'data': {'provider': id, 'expected_revision': revision},
    });
    return objects(object(output['data'])['models']);
  }

  String _catalogStamp() {
    final catalog = object(host.snapshot['model_catalog']);
    return '${number(catalog['revision']).toInt()}:${catalog['updated_at_ms'] ?? 0}';
  }

  /// Best-effort catalog references for [ids]; a missing or failed catalog
  /// leaves completion to the Node when the provider is saved.
  Future<Map<String, Json>> references(List<String> ids) async {
    final result = <String, Json>{};
    if (ids.isEmpty) return result;
    final providerName = catalogProvider(text(_provider['endpoint']));
    final cache = host.cache;
    final cacheKey =
        '${host.cacheScope}settings/model_catalog/${providerName ?? 'all'}';
    final stamp = _catalogStamp();
    final cachedModels = <String, Json>{};
    final cachedMissing = <String>{};
    var toFetch = ids;
    if (cache != null && !host.isDemo) {
      final stored =
          cache.peek<Map<String, dynamic>>(cacheKey) ??
          await cache.read(cacheKey, jsonObject);
      if (stored != null && stored['stamp'] == stamp) {
        final storedModels = object(stored['models']);
        for (final MapEntry(:key, :value) in storedModels.entries) {
          if (value is Map) cachedModels[key] = object(value);
        }
        final storedMissing = stored['missing'];
        if (storedMissing is List) {
          cachedMissing.addAll(storedMissing.whereType<String>());
        }
        final pending = <String>[];
        for (final id in ids) {
          final hit = cachedModels[id];
          if (hit != null) {
            result.putIfAbsent(id, () => hit);
          } else if (!cachedMissing.contains(id)) {
            pending.add(id);
          }
        }
        toFetch = pending;
      }
    }
    if (toFetch.isEmpty) return result;
    var fetchedAny = false;
    try {
      for (var start = 0; start < toFetch.length; start += 100) {
        final chunk = toFetch.skip(start).take(100).toList();
        Object? revision;
        Object? after;
        final foundInChunk = <String>{};
        for (var page = 0; page < 32; page++) {
          final output = await host.command('read_model_catalog', {
            'provider': providerName,
            'ids': chunk,
            'revision': revision,
            'after': after,
            'limit': 100,
          });
          fetchedAny = true;
          final data = object(output['data']);
          for (final model in objects(data['models'])) {
            final id = text(model['id']);
            if (id.isEmpty) continue;
            foundInChunk.add(id);
            result.putIfAbsent(id, () => model);
            cachedModels[id] = model;
            cachedMissing.remove(id);
          }
          revision = data['revision'];
          after = data['next'];
          if (after == null) break;
        }
        for (final id in chunk) {
          if (!foundInChunk.contains(id)) cachedMissing.add(id);
        }
      }
    } catch (_) {
      // Node catalog completion on save covers what this lookup missed.
    }
    if (fetchedAny && cache != null && !host.isDemo) {
      final payload = <String, dynamic>{
        'stamp': stamp,
        'models': cachedModels,
        'missing': cachedMissing.toList()..sort(),
      };
      cache.put(cacheKey, payload, raw: jsonEncode(payload));
    }
    return result;
  }

  Future<bool> _run(Future<void> Function() action) async {
    if (_busy || _disposed) return false;
    _busy = true;
    notifyListeners();
    try {
      await action();
      return true;
    } finally {
      _busy = false;
      if (!_disposed) notifyListeners();
    }
  }
}

/// Catalog provider for well-known endpoints, matching Node completion.
String? catalogProvider(String endpoint) =>
    switch (endpoint.trim().replaceAll(RegExp(r'/+$'), '')) {
      'https://api.openai.com/v1' => 'openai',
      'https://api.anthropic.com' => 'anthropic',
      'https://generativelanguage.googleapis.com/v1beta' => 'google',
      'https://api.deepseek.com' || 'https://api.deepseek.com/v1' => 'deepseek',
      _ => null,
    };
