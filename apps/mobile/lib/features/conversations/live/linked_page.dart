import 'package:flutter/widgets.dart';

import '../../../l10n/strings.dart';
import '../../../runtime/json.dart';
import '../../../runtime/notices.dart';
import '../../../runtime/session.dart';
import '../../../ui/kit.dart';
import '../../../ui/toast.dart';
import 'create.dart';
import 'page.dart';

/// Keeps the route in place when Node confirms a cached conversation is gone.
class LinkedConversationPage extends StatefulWidget {
  const LinkedConversationPage({
    super.key,
    required this.host,
    required this.session,
    required this.draft,
  });

  final HostConnection host;
  final Map<String, dynamic> session;
  final Widget draft;

  @override
  State<LinkedConversationPage> createState() => _LinkedConversationPageState();
}

class _LinkedConversationPageState extends State<LinkedConversationPage> {
  bool _missing = false;

  @override
  Widget build(BuildContext context) =>
      _missing || widget.session['state'] == 'removed'
      ? widget.draft
      : LiveConversationPage(
          host: widget.host,
          sessionId: widget.session['id'] as String,
          initialSession: widget.session,
          onSessionMissing: () => setState(() => _missing = true),
        );
}

/// Opens an authorized conversation on its original route. A missing catalog
/// entry may be newer than the projection, so confirm it before opening a draft.
Future<void> openLinkedConversation(
  BuildContext context,
  HostConnection host,
  String? id, {
  Map<String, dynamic>? initialSession,
  String? project,
  String? worktree,
  Future<void> Function(Widget)? present,
}) async {
  final directory = context
      .getInheritedWidgetOfExactType<SessionScope>()
      ?.notifier;
  bool available() {
    if (!context.mounted) return false;
    if (directory != null &&
        (!identical(directory.host(host.id), host) ||
            directory.isRemovingHost(host))) {
      showToast(context, context.tr('hostRemoved'));
      return false;
    }
    if (!host.connected) {
      final desktopOnline =
          host.routed && directory?.host(host.entryId)?.connected == true;
      showToast(
        context,
        context.tr(desktopOnline ? 'executorOffline' : 'desktopOffline'),
      );
      return false;
    }
    return true;
  }

  if (!available()) return;
  Map<String, dynamic>? session;
  if (id != null && id.isNotEmpty) {
    session =
        objects(
          host.snapshot['sessions'],
        ).where((row) => row['id'] == id).firstOrNull ??
        (initialSession?['id'] == id ? initialSession : null);
    if (session == null) {
      try {
        final result = await host.command('read_session', {'session': id});
        session = object(result['data']);
        if (result['kind'] != 'session' || session['id'] != id) {
          throw const CommandFailure('outcome_unknown');
        }
      } on CommandFailure catch (error) {
        if (!context.mounted || !available()) return;
        if (error.code != 'not_found' && error.code != 'permission_denied') {
          showFailure(context, error);
          return;
        }
        session = null;
      }
    }
  }
  if (!context.mounted || !available()) return;
  final draft = NewConversationPage(
    host: host,
    initialProject: project ?? session?['project'] as String?,
    initialWorktree: worktree ?? session?['worktree'] as String?,
  );
  final page = session == null
      ? draft
      : LinkedConversationPage(host: host, session: session, draft: draft);
  if (present != null) {
    await present(page);
  } else {
    await pushPage<void>(context, page);
  }
}
