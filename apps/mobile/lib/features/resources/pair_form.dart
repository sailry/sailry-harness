import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:sailry_bridge/bridge.dart';
import '../../demo/connection.dart';
import '../../l10n/strings.dart';
import '../../runtime/session.dart';
import '../../ui/form.dart';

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

  Future<void> _connect({bool demo = false}) async {
    if (_busy) return;
    setState(() {
      _busy = true;
      _failure = null;
    });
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
        host = await widget.session.pairDesktopQR(result);
      }
      if (mounted) {
        widget.session.selectHost(host.id);
        Navigator.pop(context);
      }
    } catch (error) {
      if (mounted) {
        setState(
          () => _failure = switch (error) {
            BridgeFailure(code: 'wrong_target') => 'pairWrongRole',
            BridgeFailure(code: 'not_found') => 'pairExpired',
            FormatException() => 'pairInvalid',
            PlatformException(code: 'invalid_qr') => 'pairInvalid',
            PlatformException() ||
            MissingPluginException() => 'pairCameraFailed',
            _ => 'pairFailed',
          },
        );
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
      return FormBody(
        children: [
          Text(context.tr('pairHelp'), style: const TextStyle(fontSize: 14)),
          if (_failure != null)
            Text(
              context.tr(_failure!),
              style: TextStyle(
                fontSize: 14,
                color: Theme.of(context).colorScheme.error,
              ),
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
