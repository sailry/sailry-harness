import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';

import '../../../l10n/strings.dart';
import '../../../runtime/json.dart';
import '../../../runtime/notices.dart';
import '../../../runtime/session.dart' show HostConnection;
import '../../../ui/kit.dart';
import 'controller.dart';
import 'create_sheet.dart';
import 'field_sheet.dart';
import 'parts.dart';
import 'provider_page.dart';
import 'rules.dart';
import '../../../ui/theme.dart';

List<Json> _decodeProviders(String raw) {
  final decoded = jsonDecode(raw);
  if (decoded is! List) {
    throw const FormatException('cached providers are not a list');
  }
  return objects(decoded);
}

List<Json> _sanitizeProviders(List<Json> providers) => [
  for (final provider in providers)
    Map<String, dynamic>.of(provider)..remove('secret'),
];

/// Model services of one Node, including Desktop presets and logins.
class ProvidersPage extends StatefulWidget {
  const ProvidersPage({super.key, required this.host});
  final HostConnection host;

  @override
  State<ProvidersPage> createState() => _ProvidersPageState();
}

class _ProvidersPageState extends State<ProvidersPage> {
  List<Json>? _providers;
  Object? _error;
  bool _loading = false;
  bool _liveLoaded = false;

  String get _cacheKey => '${widget.host.cacheScope}settings/providers';

  @override
  void initState() {
    super.initState();
    _seedCached();
    _load();
  }

  void _seedCached() {
    final cache = widget.host.cache;
    if (!widget.host.isDemo && cache != null) {
      final cached = cache.peek<List<Json>>(_cacheKey);
      if (cached != null) {
        _providers = cached;
        return;
      }
    }
    final snapshotProviders = objects(widget.host.snapshot['providers']);
    if (snapshotProviders.isNotEmpty) {
      _providers = snapshotProviders;
      return;
    }
    if (!widget.host.isDemo && cache != null) {
      unawaited(
        cache.read(_cacheKey, _decodeProviders).then((stored) {
          if (stored == null || !mounted || _liveLoaded || _providers != null) {
            return;
          }
          setState(() => _providers = stored);
        }),
      );
    }
  }

  Future<void> _load() async {
    setState(() => _loading = true);
    try {
      final providers = await ProviderController.list(widget.host);
      _liveLoaded = true;
      if (!widget.host.isDemo) {
        final sanitized = _sanitizeProviders(providers);
        widget.host.cache?.put(
          _cacheKey,
          sanitized,
          raw: jsonEncode(sanitized),
        );
      }
      if (mounted) {
        setState(() {
          _providers = providers;
          _error = null;
        });
      }
    } catch (error) {
      if (!mounted) return;
      if (_providers == null) {
        setState(() => _error = error);
      } else {
        showFailure(context, error);
      }
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  Set<String> _names([String? except]) => {
    for (final provider in _providers ?? const <Json>[])
      if (provider['id'] != except) text(provider['name']),
  };

  Future<void> _open(Json provider) async {
    await pushPage(
      context,
      ProviderPage(
        controller: ProviderController(widget.host, provider),
        names: _names(text(provider['id'])),
      ),
    );
    if (mounted) await _load();
  }

  Future<void> _create() async {
    final provider = await createProvider(
      context,
      host: widget.host,
      names: _names(),
    );
    if (provider != null && mounted) await _open(provider);
  }

  @override
  Widget build(BuildContext context) {
    final providers = _providers;
    return PageFrame(
      title: context.tr('providers'),
      loading: _loading && providers == null,
      onRefresh: _load,
      actions: [
        if (providers != null)
          RoundButton(
            icon: 'plus',
            tooltip: context.tr('providerNew'),
            onPressed: _create,
          ),
      ],
      failure: providers == null && _error != null
          ? FailureState(
              icon: 'spark',
              message: failureText(_error!, translate: context.tr),
              onRetry: _load,
            )
          : null,
      empty: providers?.isEmpty == true
          ? EmptyState(icon: 'spark', message: context.tr('providerEmpty'))
          : null,
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (providers != null && providers.isNotEmpty)
            Surface(
              padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 4),
              child: Column(
                children: [
                  for (final (index, provider) in providers.indexed)
                    _ProviderRow(
                      provider: provider,
                      divider: index < providers.length - 1,
                      onTap: () => _open(provider),
                    ),
                ],
              ),
            ),
          if (providers != null) ...[
            const SizedBox(height: 12),
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 8),
              child: Text(
                context.tr('providerDesktopHint'),
                textAlign: TextAlign.center,
                style: dimText(context, TypeScale.caption),
              ),
            ),
          ],
        ],
      ),
    );
  }
}

class _ProviderRow extends StatelessWidget {
  const _ProviderRow({
    required this.provider,
    required this.divider,
    required this.onTap,
  });
  final Json provider;
  final bool divider;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final name = text(provider['name']);
    final count = models(provider).length;
    final detail = apiLabel(context, text(provider['api']));
    return Opacity(
      opacity: provider['enabled'] == false ? .45 : 1,
      child: InkWell(
        onTap: onTap,
        child: DecoratedBox(
          decoration: BoxDecoration(
            border: divider
                ? Border(bottom: BorderSide(color: colors.outlineVariant))
                : null,
          ),
          child: Padding(
            padding: const EdgeInsets.symmetric(vertical: 11),
            child: Row(
              children: [
                ProviderAvatar(name),
                const SizedBox(width: 12),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        name,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(
                          fontSize: TypeScale.body,
                          fontWeight: FontWeight.w500,
                        ),
                      ),
                      // No protocol line when there is none, so the name
                      // centers.
                      if (detail.isNotEmpty) ...[
                        const SizedBox(height: 2),
                        Text(
                          detail,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: dimText(context, TypeScale.caption),
                        ),
                      ],
                    ],
                  ),
                ),
                const SizedBox(width: 8),
                Text(
                  context
                      .tr('providerModelCount')
                      .replaceAll('{count}', '$count'),
                  style: TextStyle(
                    fontSize: TypeScale.secondary,
                    color: colors.onSurfaceVariant,
                  ),
                ),
                const SizedBox(width: 8),
                AppIcon('chevron', color: colors.onSurfaceVariant),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
