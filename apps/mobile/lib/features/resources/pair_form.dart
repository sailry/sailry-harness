import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:sailry_bridge/bridge.dart';
import '../../demo/connection.dart';
import '../../l10n/strings.dart';
import '../../runtime/session.dart';
import '../../ui/form.dart';
import '../../ui/theme.dart';

class PairForm extends StatefulWidget {
  const PairForm({super.key, required this.session});
  final AppSession session;
  @override
  State<PairForm> createState() => _PairFormState();
}

class _PairFormState extends State<PairForm> {
  static const _scanner = MethodChannel('sailry/pairing_scanner');
  bool _busy = false;
  String? _failure;
  String? _failureDetail;
  bool _networkHint = false;

  static const _preflightTimeout = Duration(milliseconds: 2500);

  Future<bool> _preflightNetwork(String origin) async {
    try {
      final status = await _scanner
          .invokeMethod<String>(
            'preflightNetwork',
            origin.isEmpty ? null : origin,
          )
          .timeout(_preflightTimeout, onTimeout: () => null);
      return status == 'restricted';
    } on MissingPluginException {
      return false;
    } on PlatformException {
      return false;
    }
  }

  static String? _describeError(Object error) {
    return switch (error) {
      BridgeFailure(:final code, :final message) =>
        message.trim().isEmpty
            ? code
            : (code.trim().isEmpty ? message.trim() : '$code: ${message.trim()}'),
      PlatformException(:final code, :final message) =>
        (message ?? '').trim().isEmpty
            ? code
            : '$code: ${message!.trim()}',
      FormatException(:final message) =>
        message.trim().isEmpty ? null : message.trim(),
      _ => error.toString().trim().isEmpty ? null : error.toString().trim(),
    };
  }

  static bool _looksLikeNetworkBlocked(Object error, bool restricted) {
    if (restricted) return true;
    if (error is BridgeFailure) {
      final lower = '${error.code} ${error.message}'.toLowerCase();
      return error.code == 'unavailable' ||
          error.code == 'network' ||
          error.code == 'timeout' ||
          lower.contains('no route to host') ||
          lower.contains('operation not permitted') ||
          lower.contains('unreachable') ||
          lower.contains('timeout') ||
          lower.contains('timed out') ||
          lower.contains('lookup') ||
          lower.contains('dial');
    }
    return false;
  }

  Future<void> _connect({bool demo = false}) async {
    if (_busy) return;
    setState(() {
      _busy = true;
      _failure = null;
      _failureDetail = null;
      _networkHint = false;
    });
    var restricted = false;
    try {
      final HostConnection host;
      if (demo) {
        host = await widget.session.pairPin(DemoConnection.pairingCode);
      } else {
        final result = await _scanner.invokeMethod<String>(
          'scan',
          context.tr('pairTitle'),
        );
        if (result == null || !mounted) return;
        final parsed = AppSession.parseDesktopPairingQR(result);
        restricted = await _preflightNetwork(parsed.origin);
        if (!mounted) return;
        host = await widget.session.pairPin(parsed.pin, origin: parsed.origin);
      }
      if (mounted) {
        widget.session.selectHost(host.id);
        Navigator.pop(context);
      }
    } catch (error) {
      if (mounted) {
        setState(() {
          _failure = switch (error) {
            BridgeFailure(code: 'wrong_target') => 'pairWrongRole',
            BridgeFailure(code: 'not_found') => 'pairExpired',
            FormatException() => 'pairInvalid',
            PlatformException(code: 'invalid_qr') => 'pairInvalid',
            PlatformException() ||
            MissingPluginException() => 'pairCameraFailed',
            _ => 'pairFailed',
          };
          _failureDetail = _describeError(error);
          _networkHint = _looksLikeNetworkBlocked(error, restricted);
        });
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: widget.session,
    builder: (context, _) {
      final enabled = !_busy && widget.session.ready;
      final scheme = Theme.of(context).colorScheme;
      return FormBody(
        children: [
          Text(context.tr('pairHelp'), style: const TextStyle(fontSize: TypeScale.secondary)),
          if (_failure != null)
            Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Text(
                  context.tr(_failure!),
                  style: TextStyle(fontSize: TypeScale.secondary, color: scheme.error),
                ),
                if (_networkHint) ...[
                  const SizedBox(height: 4),
                  Text(
                    context.tr('pairNetworkHint'),
                    style: TextStyle(
                      fontSize: TypeScale.caption,
                      color: scheme.onSurfaceVariant,
                    ),
                  ),
                ],
                if (_failureDetail != null && _failureDetail!.isNotEmpty) ...[
                  const SizedBox(height: 6),
                  Container(
                    padding: const EdgeInsets.symmetric(
                      horizontal: 10,
                      vertical: 8,
                    ),
                    decoration: BoxDecoration(
                      color: scheme.errorContainer.withValues(alpha: 0.25),
                      borderRadius: BorderRadius.circular(8),
                    ),
                    child: SelectableText(
                      _failureDetail!,
                      style: TextStyle(
                        fontSize: TypeScale.caption,
                        color: scheme.onSurfaceVariant,
                        height: 1.35,
                      ),
                    ),
                  ),
                ],
              ],
            ),
          FilledButton.icon(
            onPressed: enabled ? _connect : null,
            icon: const Icon(Icons.qr_code_scanner, size: 18),
            label: Text(context.tr(_busy ? 'pairing' : 'pairAction')),
          ),
          TextButton(
            onPressed: enabled ? () => _connect(demo: true) : null,
            child: Text(context.tr('pairDemo')),
          ),
        ],
      );
    },
  );
}
