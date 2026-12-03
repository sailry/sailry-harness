import 'package:flutter/material.dart';

import '../../../l10n/strings.dart';
import '../../../runtime/json.dart';
import '../../../runtime/session.dart';
import '../../../shell/assembly.dart';
import '../../../ui/identity_avatar.dart';
import '../../../ui/kit.dart';
import '../../../ui/theme.dart';
import '../../../ui/toast.dart';
import '../conversation_frame.dart';
import '../message_composer.dart';
import '../welcome.dart';
import 'attachments.dart';
import 'draft_attachments.dart';
import 'creation_draft.dart';
import 'draft_settings.dart';
import 'page.dart';
import 'presentation.dart' show failureLabel;
import 'team.dart';
import 'member_mentions.dart';

/// A local draft becomes a Node session only when the first message is sent.
class NewConversationPage extends StatefulWidget {
  const NewConversationPage({
    super.key,
    required this.host,
    this.initialProject,
    this.initialWorktree,
    this.initialTeam,
    this.initialRole,
    this.initialAssociation,
  });
  final HostConnection host;
  final String? initialProject;
  final String? initialWorktree;
  final Map<String, dynamic>? initialTeam;
  final Map<String, dynamic>? initialRole;
  final Map<String, dynamic>? initialAssociation;

  @override
  State<NewConversationPage> createState() => _NewConversationPageState();
}

class _NewConversationPageState extends State<NewConversationPage> {
  final _inputFocus = FocusNode();
  late final _creation = CreationDraft.retain(
    widget.host,
    initialProject: widget.initialProject,
    initialWorktree: widget.initialWorktree,
    initialTeam: widget.initialTeam,
    initialRole: widget.initialRole,
    initialAssociation: widget.initialAssociation,
  );

  TextEditingController get _draft => _creation.input;
  List<PickedAttachment> get _files => _creation.files;

  @override
  void initState() {
    super.initState();
    _creation.addListener(_changed);
  }

  void _changed() => setState(() {});

  @override
  void dispose() {
    _creation.removeListener(_changed);
    _creation.release();
    _inputFocus.dispose();
    super.dispose();
  }

  void _prompt(String prompt) {
    if (_creation.busy || _creation.uncertain || _creation.attaching) return;
    final content = _draft.text.trim().isEmpty
        ? prompt
        : '${_draft.text}\n\n$prompt';
    _draft.value = TextEditingValue(
      text: content,
      selection: TextSelection.collapsed(offset: content.length),
    );
    _inputFocus.requestFocus();
  }

  Map<String, dynamic>? get _groupAssociation {
    if (widget.initialAssociation != null) return widget.initialAssociation;
    if (_creation.project == null && _creation.selectedTeam != null) {
      return MobileAssemblyScope.maybeOf(
        context,
      )?.groupChatAssociation?.call(_creation.selectedTeam!);
    }
    return null;
  }

  Future<void> _send() {
    return _settle(
      () => _creation.send(
        message: _draft.text,
        attachments: [for (final file in _files) text(file.attachment['id'])],
        association: _groupAssociation,
      ),
    );
  }

  Future<void> _check() => _settle(_creation.check);

  Future<void> _settle(Future<void> Function() operation) async {
    try {
      await operation();
      if (mounted && _creation.unavailable) {
        _creation.clearInput();
        showToast(context, context.tr('conversationUnavailable'));
        await Navigator.maybePop(context);
      }
    } catch (error) {
      if (mounted) {
        showToast(context, failureLabel(error, translate: context.tr));
      }
    }
  }

  Future<void> _attach() async {
    final tree = text(_creation.worktree?['id']);
    if (_creation.attaching || tree.isEmpty) return;
    _creation.attaching = true;
    try {
      final file = await pickAttachment(widget.host, tree);
      if (mounted && file != null) {
        _files.add(file);
      }
    } catch (error) {
      if (mounted) {
        showToast(context, failureLabel(error, translate: context.tr));
      }
    } finally {
      _creation.attaching = false;
    }
  }

  void _settings() => showAppSheet(
    context,
    context.tr('modelPicker'),
    child: ListenableBuilder(
      listenable: _creation,
      builder: (context, _) => DraftSettings(
        host: widget.host,
        projects: objects(widget.host.snapshot['projects']),
        worktrees: _creation.worktrees,
        project: _creation.project,
        worktree: _creation.worktree,
        providers: _creation.providers,
        config: _creation.config,
        team: TeamChoices(
          listenable: _creation,
          read: () => _creation.team,
          onTeam: (team) async => _creation.selectTeam(team),
          onMember: (role, model) async =>
              _creation.configureMember(role, model),
        ),
        locationEnabled: _creation.locationEditable,
        onProject: (project) => _creation.project = project,
        onWorktree: _creation.selectWorktree,
        onConfig: _creation.configure,
      ),
    ),
  );

  @override
  Widget build(BuildContext context) {
    if (_creation.created case final session?) {
      if (ModalRoute.of(context)?.isCurrent != false) _creation.presented();
      return LiveConversationPage(
        key: ValueKey(session['id']),
        host: widget.host,
        sessionId: session['id'] as String,
        initialSession: session,
      );
    }
    return ListenableBuilder(
      listenable: widget.host,
      builder: (context, _) {
        final editable =
            !_creation.busy &&
            !_creation.uncertain &&
            !_creation.attaching &&
            !_creation.unavailable;
        final message = _creation.unavailable
            ? 'conversationUnavailable'
            : !widget.host.connected
            ? 'conversationOffline'
            : _creation.project != null && _creation.worktree == null
            ? 'resourceNoWorkspace'
            : !_creation.hasModel
            ? 'conversationNoModel'
            : 'conversationEmpty';
        final isBotOrGroupDraft =
            widget.initialRole != null ||
            widget.initialTeam != null ||
            widget.initialAssociation != null;
        final draftTitle = text(
          widget.initialRole?['name'],
          text(
            widget.initialTeam?['name'],
            widget.initialAssociation?['id'] == 'sailry'
                ? context.tr('generalAssistant')
                : context.tr('newConversation'),
          ),
        );
        return ConversationFrame(
          title: draftTitle,
          leading: isBotOrGroupDraft
              ? null
              : Align(
                  alignment: Alignment.centerLeft,
                  child: Surface(
                    radius: 20,
                    padding: EdgeInsets.zero,
                    child: IconButton(
                      style: IconButton.styleFrom(
                        fixedSize: const Size.square(36),
                        minimumSize: const Size.square(36),
                        padding: EdgeInsets.zero,
                        tapTargetSize: MaterialTapTargetSize.shrinkWrap,
                      ),
                      icon: const AppIcon('settings', size: 18),
                      tooltip: context.tr('modelPicker'),
                      onPressed: editable ? _settings : null,
                    ),
                  ),
                ),
          actions: const [],
          bodyBuilder: (context, bottomInset) => Padding(
            padding: EdgeInsets.only(
              top: ConversationFrame.contentInset(context),
              bottom: bottomInset,
            ),
            child: message == 'conversationEmpty' && !_creation.uncertain
                ? (isBotOrGroupDraft
                      ? _BotDraftWelcome(
                          name: draftTitle,
                          role: widget.initialRole,
                          team: widget.initialTeam,
                          members: _creation.team.members,
                          isAssistant:
                              widget.initialAssociation?['id'] == 'sailry',
                        )
                      : ConversationWelcome(
                          onPrompt: editable ? _prompt : null,
                        ))
                : !widget.host.connected ||
                      _creation.uncertain ||
                      _creation.unavailable
                ? FailureState(
                    icon: 'chat',
                    message: context.tr(
                      _creation.uncertain ? 'conversationUnknown' : message,
                    ),
                    action: !_creation.canCheck
                        ? null
                        : FilledButton(
                            onPressed: _creation.busy || !widget.host.connected
                                ? null
                                : _check,
                            child: Text(context.tr('conversationCheckResult')),
                          ),
                  )
                : EmptyState(icon: 'chat', message: context.tr(message)),
          ),
          composer: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              if (_groupAssociation != null)
                MemberMentionBar(
                  input: _creation.input,
                  members: _creation.team.mentionMembers(directory: true),
                  enabled: editable,
                ),
              MessageComposer(
                controller: _draft,
                focusNode: _inputFocus,
                attached: false,
                attachments: _files.isEmpty
                    ? null
                    : DraftAttachments(
                        attachments: _files,
                        onRemove: (file) {
                          if (editable) setState(() => _files.remove(file));
                        },
                      ),
                busy: false,
                enabled: editable,
                sendEnabled:
                    widget.host.connected &&
                    (_creation.project == null || _creation.worktree != null) &&
                    _creation.hasModel,
                attachmentsEnabled:
                    !widget.host.isDemo &&
                    widget.host.connected &&
                    _creation.worktree != null,
                onAttachment: (_) => _attach(),
                onStop: () {},
                onSend: _send,
              ),
            ],
          ),
        );
      },
    );
  }
}

class _BotDraftWelcome extends StatelessWidget {
  const _BotDraftWelcome({
    required this.name,
    required this.role,
    required this.team,
    required this.members,
    required this.isAssistant,
  });

  final String name;
  final Map<String, dynamic>? role;
  final Map<String, dynamic>? team;
  final List<Map<String, dynamic>> members;
  final bool isAssistant;

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final description = text(
      role?['description'],
      text(
        team?['description'],
        isAssistant ? context.tr('generalAssistantWelcome') : '',
      ),
    );

    Widget avatar;
    if (team != null) {
      avatar = SquadAvatar(id: text(team?['id']), members: members, size: 72);
    } else if (isAssistant) {
      avatar = const IdentityAvatar(
        identity: {
          'id': 'sailry',
          'appearance': {'icon': 'ow-sailry'},
        },
        fallback: 'bot',
        size: 72,
      );
    } else {
      avatar = IdentityAvatar(identity: role, fallback: 'bot', size: 72);
    }

    return Center(
      key: const ValueKey('bot-draft-welcome'),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 28),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            avatar,
            const SizedBox(height: 14),
            Text(
              name,
              textAlign: TextAlign.center,
              style: TextStyle(
                fontSize: TypeScale.heading,
                fontWeight: FontWeight.w600,
                color: colors.onSurface,
              ),
            ),
            if (description.isNotEmpty) ...[
              const SizedBox(height: 8),
              Text(
                description,
                textAlign: TextAlign.center,
                maxLines: 3,
                overflow: TextOverflow.ellipsis,
                style: TextStyle(
                  fontSize: TypeScale.secondary,
                  color: colors.onSurfaceVariant,
                  height: 1.45,
                ),
              ),
            ],
            if (team != null && members.isNotEmpty) ...[
              const SizedBox(height: 14),
              Wrap(
                alignment: WrapAlignment.center,
                spacing: 8,
                runSpacing: 6,
                children: [
                  for (final member in members)
                    Chip(
                      avatar: IdentityAvatar(
                        identity: member,
                        fallback: 'bot',
                        size: 20,
                      ),
                      label: Text(
                        text(member['name']),
                        style: const TextStyle(fontSize: TypeScale.caption),
                      ),
                      visualDensity: VisualDensity.compact,
                    ),
                ],
              ),
            ],
          ],
        ),
      ),
    );
  }
}
