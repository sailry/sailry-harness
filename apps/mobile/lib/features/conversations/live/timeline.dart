import 'package:flutter/foundation.dart' show ValueListenable, mapEquals;
import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart' show RenderSliverList;

import '../../../l10n/strings.dart';
import '../../../runtime/json.dart';
import '../../../runtime/session.dart';
import '../../../ui/identity_avatar.dart';
import '../../../ui/theme.dart';
import '../user_message.dart';
import '../../../content/markdown.dart';
import '../../../content/attachment.dart';
import '../../../content/image_reference.dart';
import '../../../content/images.dart';
import '../../../content/visuals.dart';
import '../../resources/file_draft.dart';
import 'presentation.dart';
import 'tool_record.dart';
import 'tool_display.dart';
export 'tool_record.dart' show ToolRecord;
import 'activity.dart';
import 'tool_fold.dart';
import 'tool_heading.dart';
import 'tool_row.dart';
import 'turn_frame.dart';
import 'children.dart';
import 'connection_status.dart';
import 'background_data.dart';
import 'sources.dart';
import 'links.dart';
import 'references.dart';
import 'turn_actions.dart';
import 'turn_changes.dart';
import 'files.dart';
import 'artifacts.dart';
import 'publications.dart';
import 'transcript_alignment.dart';
import 'transcript_index.dart';
import '../../resources/artifact/submission.dart';

/// Renders complete shared Client projections. Call association and streaming
/// replacement are owned by Client, never reconstructed by the mobile UI.
///
/// Turns are built lazily from the newest, so opening a long conversation lays
/// out only the visible turns.
class LiveTimeline extends StatefulWidget {
  const LiveTimeline({
    super.key,
    required this.transcript,
    required this.connected,
    required this.controller,
    required this.padding,
    this.older = const [],
    required this.session,
    required this.host,
    required this.command,
    this.onPlanFeedback,
    this.pendingPlanFeedback,
    this.onOpenChild,
    this.onOpenSession,
    this.onTurnAction,
    this.turnKey,
    this.canRestore,
    this.canChangeHistory = true,
    this.sending = false,
    this.artifactActions,
    this.artifactChanges,
    this.toolOutput,
  });
  final TranscriptIndex transcript;
  final bool connected;
  final ScrollController controller;
  final EdgeInsets padding;

  /// Keyed items shown above the oldest loaded turn.
  final List<Widget> older;
  final Map<String, dynamic> session;
  final HostConnection host;
  final ConversationCommand command;
  final Future<void> Function(String question, String message)? onPlanFeedback;
  final String? Function(String question)? pendingPlanFeedback;
  final ValueChanged<Map<String, dynamic>>? onOpenChild;

  final bool Function(String link)? onOpenSession;
  final void Function(String action, String turn)? onTurnAction;
  final Key Function(String turn)? turnKey;
  final bool Function()? canRestore;
  final bool canChangeHistory;
  final bool sending;
  final ArtifactActions? artifactActions;
  final ValueListenable<Map<String, dynamic>>? artifactChanges;
  final ToolSelectionChanged? toolOutput;

  @override
  State<LiveTimeline> createState() => _LiveTimelineState();
}

class _LiveTimelineState extends State<LiveTimeline> {
  final _documents = <String, FileDocument>{};

  /// Each built turn's widget for the inputs in [_turnInputs]. A rebuild
  /// that keeps the same projection, as a route transition, the keyboard or
  /// the composer causes, returns the same widgets, so Flutter skips their
  /// subtrees; a new projection or a changed input builds turns again.
  /// The host's snapshot and child targets are replaced when they change, so
  /// their identity covers child links and file roots. The session is copied
  /// on each page build, so it is compared by its entries.
  final _turns = <Object?, Widget>{};
  Object? _turnInputs;
  Map<String, dynamic>? _turnSession;

  @override
  void dispose() {
    _turns.clear();
    _documents.clear();
    _turnInputs = null;
    _turnSession = null;
    super.dispose();
  }

  String _rolesSignature(Object? rawRoles) {
    final roles = objects(rawRoles);
    if (roles.isEmpty) return '';
    final buffer = StringBuffer();
    for (final role in roles) {
      buffer
        ..write(role['id'])
        ..write(':')
        ..write(role['revision'])
        ..write(':')
        ..write(role['name'])
        ..write('\u0000');
    }
    return buffer.toString();
  }

  String _childTargetsSignature(Map<String, dynamic> targets) {
    if (targets.isEmpty) return '';
    final buffer = StringBuffer();
    for (final entry in targets.entries) {
      buffer
        ..write(entry.key)
        ..write('=')
        ..write(entry.value)
        ..write('\u0000');
    }
    return buffer.toString();
  }

  @override
  Widget build(BuildContext context) {
    final transcript = widget.transcript;
    final session = widget.session;
    final host = widget.host;
    final command = widget.command;
    final onOpenChild = widget.onOpenChild;
    final onTurnAction = widget.onTurnAction;
    final turnKey = widget.turnKey;
    final canRestore = widget.canRestore;
    final canChangeHistory = widget.canChangeHistory;
    final page = transcript.page;
    final runs = transcript.timeline;
    final colors = Theme.of(context).colorScheme;
    final connected = host.connected && widget.connected;
    ConversationLinks links(String worktree) => ConversationLinks(
      host,
      worktree,
      session: session['id'] as String?,
      documents: _documents,
      openSession: (link) => widget.onOpenSession?.call(link) ?? false,
    );
    Map<String, dynamic>? resolveSpeakerIdentity(
      String speaker,
      String speakerRole,
    ) {
      final roles = objects(host.snapshot['roles']);
      if (speakerRole.isNotEmpty) {
        for (final role in roles) {
          if (text(role['id']) == speakerRole) return role;
        }
      }
      if (speaker.isNotEmpty) {
        for (final role in roles) {
          if (text(role['name']) == speaker) return role;
        }
      }
      if (speakerRole.isNotEmpty) return {'id': speakerRole};
      return null;
    }

    Widget part(
      Map<String, dynamic> entry,
      Map<String, dynamic> part,
      int index,
      bool retrying, {
      bool continuing = false,
      bool interactive = true,
      bool selectable = true,
      String speaker = '',
      String speakerRole = '',
    }) {
      final data = part['data'];
      switch (part['kind']) {
        case 'text':
          final worktree = transcript.worktree(entry['turn'], session);
          final answer = MarkdownContent(
            data as String,
            selectable: selectable,
            onOpenLink: links(worktree).openUri,
            imageBuilder: (uri, _, alt) {
              final reference = imageReference(uri);
              if (reference == null) return contentImage(host, worktree, uri);
              final image = transcript.image(reference);
              if (image == null) {
                return Text(
                  [
                    if (alt != null && alt.trim().isNotEmpty) alt.trim(),
                    context.tr('conversationImageUnavailable'),
                  ].join(' · '),
                  style: TextStyle(color: colors.onSurfaceVariant),
                );
              }
              return AttachmentView(
                key: ValueKey(('reference', reference.call, reference.index)),
                host: host,
                attachment: object(image['attachment']),
                image: image,
                session: session['id'] as String,
              );
            },
          );
          final speakerIdentity = speaker.isEmpty
              ? null
              : resolveSpeakerIdentity(speaker, speakerRole);
          return Padding(
            padding: const EdgeInsets.only(bottom: 16),
            child: speaker.isEmpty
                ? answer
                : Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: [
                      Row(
                        children: [
                          IdentityAvatar(
                            key: ValueKey(
                              'speaker-avatar-${speakerRole.isNotEmpty ? speakerRole : speaker}',
                            ),
                            identity: speakerIdentity,
                            fallback: 'bot',
                            size: 20,
                          ),
                          const SizedBox(width: 6),
                          Expanded(
                            child: Text(
                              speaker,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: Theme.of(context).textTheme.labelLarge
                                  ?.copyWith(color: colors.onSurfaceVariant),
                            ),
                          ),
                        ],
                      ),
                      const SizedBox(height: 6),
                      answer,
                    ],
                  ),
          );
        case 'thinking':
          // Reasoning stays out of the mobile transcript; tools merge around it.
          return const SizedBox.shrink();
        case 'compaction':
          // The summary is model context; the transcript only marks where it happened.
          return Padding(
            key: ValueKey('summary-${entry['id']}-$index'),
            padding: const EdgeInsets.only(bottom: 8),
            child: ActivityText(
              context.tr('conversationCompacted'),
              active: false,
            ),
          );
        case 'attachment':
          final attachment = object(data);
          return AttachmentView(
            host: host,
            attachment: attachment,
            session: session['id'] as String?,
          );
        case 'image':
          final image = object(data);
          return AttachmentView(
            key: ValueKey((entry['id'], index, image['part'], image['index'])),
            host: host,
            attachment: object(image['attachment']),
            image: image,
            session: session['id'] as String,
          );
        case 'resource':
          final resource = object(data);
          if (resource['type'] == 'computer_screen_wait') {
            return Padding(
              padding: const EdgeInsets.only(bottom: 8),
              child: Text(
                context
                    .tr('computerScreenWait')
                    .replaceAll('{owner}', text(resource['owner'])),
                style: TextStyle(
                  fontSize: TypeScale.secondary,
                  color: Theme.of(context).colorScheme.onSurfaceVariant,
                ),
              ),
            );
          }
          if (resource['type'] == 'compaction_failure') {
            return ErrorDetails(
              key: PageStorageKey('compaction-error-${entry['id']}-$index'),
              reason: text(
                object(resource['failure'])['cause'],
                context.tr('conversationFailedStatus'),
              ),
            );
          }
          if (resource['type'] == 'output_limit') {
            return Padding(
              key: ValueKey('limit-${entry['id']}-$index'),
              padding: const EdgeInsets.only(bottom: 8),
              child: ToolRow(
                icon: 'info',
                label: context.tr('conversationOutputLimit'),
                tone: RowTone.pending,
              ),
            );
          }
          // The Node numbers its quiet first resend 0, which shows no row.
          if (!_shownRetry(resource)) {
            return const SizedBox.shrink();
          }
          return Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: ActivityText(
              context
                  .tr(
                    retrying
                        ? 'conversationModelRetrying'
                        : 'conversationModelRetried',
                  )
                  .replaceAll('{attempt}', '${resource['attempt']}')
                  .replaceAll('{limit}', '${resource['limit']}'),
              active: retrying,
            ),
          );
        case 'tool_call':
        case 'tool_result':
          final call = transcript.call(entry['id'], index);
          if (call == null) return const SizedBox.shrink();
          return ToolRecord(
            key: ValueKey((
              'tool',
              entry['id'],
              index,
              interactive ? 'card' : 'row',
            )),
            call: call,
            background: transcript.backgroundOf(call),
            page: page,
            session: session,
            command: command,
            onPlanFeedback: widget.onPlanFeedback,
            pendingPlanFeedback: widget.pendingPlanFeedback,
            enabled: connected,
            continuing: continuing,
            interactive: interactive,
            toolOutput: widget.toolOutput,
          );
        case 'reference':
          return MessageReferences(
            documents: _documents,
            references: [object(data)],
            host: host,
            worktree: transcript.worktree(entry['turn'], session),
            session: session['id'] as String?,
          );
        default:
          return const SizedBox.shrink();
      }
    }

    Widget turn(Map<String, dynamic> run) {
      final rows = transcript.entriesOf(run['turn']);
      final turnCalls = transcript.callsOf(run['turn']);
      final worktree = transcript.worktree(run['turn'], session);
      final active = activeRun(run);
      // Delivered input divides the reply; status and actions stay on the last.
      final segments = transcript.segmentsOf(run['turn']);
      if (segments.isEmpty) segments.add((inputs: [], rows: []));
      final last = segments.last.rows.lastOrNull;
      final waiting = turnCalls.any(
        (call) =>
            object(call['approval'])['state'] == 'pending' ||
            object(object(call['question'])['state'])['kind'] == 'pending',
      );
      final running = turnCalls.any((call) => call['state'] == 'running');
      final lastCall = last == null
          ? null
          : transcript.call(last.$1['id'], last.$2);
      final continuingTools =
          connected &&
          run['status'] == 'running' &&
          !waiting &&
          lastCall != null &&
          ['tool_call', 'tool_result'].contains(last?.$3['kind']) &&
          object(lastCall['question']).isEmpty;
      final waitingChildren = transcript.waitingOf(run['turn']);
      final phase = last != null && _modelRetry(last.$3)
          ? null
          : run['status'] == 'queued'
          ? 'conversationQueued'
          : run['status'] == 'stopping'
          ? 'conversationStopping'
          : object(run['waiting'])['kind'] == 'controller_login'
          ? 'conversationWaitingController'
          : run['kind'] == 'compaction'
          ? 'conversationCompacting'
          : waiting
          ? 'conversationWaiting'
          : waitingChildren != null ||
                continuingTools ||
                running ||
                transcript.hasActiveChild(run['turn'])
          ? null
          : last?.$3['kind'] == 'text'
          ? 'conversationGenerating'
          : 'thinkingNow';
      final latestTurn = identical(run, transcript.latest);
      // Older settled answers trade text selection for long-press actions.
      final pressable = !active && !latestTurn && onTurnAction != null;
      final cards = <Widget>[];
      Widget? live;
      final progressCall = turnCalls
          .where((call) => call['progress'] != null)
          .lastOrNull;
      var progressShown = false;
      final copy = rows
          .where((entry) => entry['author'] != 'user')
          .expand((entry) => objects(entry['parts']))
          .where((part) => part['kind'] == 'text')
          .map((part) => text(part['data']))
          .join('\n\n');
      final canEdit =
          canChangeHistory &&
          transcript.canEdit(run['turn']) &&
          segments.any(
            (segment) => segment.inputs.any((input) => input.canonical),
          );
      final canRewind =
          canChangeHistory && !noticeTurn(run) && run != transcript.runs.last;
      final body = <Widget>[];
      for (final (segmentIndex, segment) in segments.indexed) {
        final settled = segmentIndex < segments.length - 1;
        final visible = segment.rows;
        final split =
            visible.lastIndexWhere((row) => row.$3['work'] == true) + 1;
        final steps = <Widget>[];
        // Each step's call to fold by tool, null for a step keeping its own
        // place, and the calls the turn's summary counts.
        final stepCalls = <Map<String, dynamic>?>[];
        final summaryCalls = <Map<String, dynamic>>[];
        final answerParts = <Widget>[];
        var count = 0;
        Set<Object?>? signedEntries;
        for (final (position, row) in visible.indexed) {
          final (entry, index, value) = row;
          final call = transcript.call(entry['id'], index);
          final childReferences = objects(call?['children']);
          if (call?['progress'] != null && progressShown) continue;
          final continuing = continuingTools && row == last;
          final speaker = value['kind'] == 'text' ? text(entry['speaker']) : '';
          final speakerRole = value['kind'] == 'text'
              ? text(entry['speaker_role'])
              : '';
          final work =
              position < split && value['kind'] != 'image' && speaker.isEmpty;
          final pending = work && call != null && pendingTool(call);
          final childRuns = [
            for (final reference in childReferences)
              transcript.childRecords[reference['index'] as int],
          ];
          final rendered = call?['progress'] != null
              ? ToolHeading(
                  key: ValueKey('progress-${run['turn']}'),
                  call: progressCall!,
                  running: continuingTools && lastCall['progress'] != null,
                )
              : childReferences.isNotEmpty
              ? Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    for (final (position, reference) in childReferences.indexed)
                      ChildTask(
                        host: host,
                        child: childRuns[position],
                        continuing: continuing,
                        title: text(
                          object(object(value['data'])['summary'])['title'],
                          text(
                            childRuns[position]['name'],
                            context.tr('conversationChild'),
                          ),
                        ),
                        connected: connected,
                        onOpen:
                            onOpenChild == null ||
                                childSession(host, reference) == null
                            ? null
                            : () => onOpenChild(reference),
                      ),
                  ],
                )
              : part(
                  entry,
                  value,
                  index,
                  active && connected && row == last,
                  continuing: continuing,
                  interactive: !pending,
                  selectable: !pressable,
                  speaker:
                      speaker.isNotEmpty &&
                          (signedEntries ??= <Object?>{}).add(entry['id'])
                      ? speaker
                      : '',
                  speakerRole: speakerRole,
                );
          if (call?['progress'] != null) progressShown = true;
          if (rendered is SizedBox) continue;
          if (!work) {
            answerParts.add(rendered);
            continue;
          }
          steps.add(rendered);
          stepCalls.add(
            call == null ||
                    call['progress'] != null ||
                    childReferences.isNotEmpty ||
                    pending
                ? null
                : call,
          );
          if (call == null) continue;
          if (call['progress'] == null) summaryCalls.add(call);
          count += childReferences.isEmpty ? 1 : childReferences.length;
          if (!active) continue;
          if (pending) {
            // Decisions stay actionable below the answer while steps collapse.
            cards.add(part(entry, value, index, false, continuing: continuing));
          } else if (call['state'] == 'running' ||
              continuing ||
              childRuns.any((child) => activeRun(object(child['run'])))) {
            live = rendered;
          }
        }
        body.addAll([
          for (final (position, input) in segment.inputs.indexed)
            UserBubble(
              key: ValueKey(('input', input.turn, segmentIndex, position)),
              onEdit:
                  onTurnAction == null ||
                      !canChangeHistory ||
                      !input.canonical ||
                      !transcript.canEdit(input.turn)
                  ? null
                  : () => onTurnAction('edit', input.turn),
              text: input.text,
              attachment: input.attachments.isEmpty && input.references.isEmpty
                  ? null
                  : Column(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        if (input.references.isNotEmpty)
                          MessageReferences(
                            documents: _documents,
                            host: host,
                            worktree: transcript.worktree(input.turn, session),
                            session: session['id'] as String?,
                            references: input.references,
                            attachments: input.attachments,
                          ),
                        for (final attachment in input.attachments)
                          AttachmentView(
                            host: host,
                            attachment: attachment,
                            session: session['id'] as String?,
                          ),
                      ],
                    ),
            ),
          TurnFrame(
            key: ValueKey(
              settled
                  ? 'turn-${run['turn']}-$segmentIndex'
                  : 'turn-${run['turn']}',
            ),
            run: run,
            connected: connected,
            steps: foldToolSteps(steps, stepCalls, turn: run['turn'] as Object),
            summary: summaryCalls.isEmpty
                ? null
                : toolSummary(
                    context,
                    summaryCalls,
                    busy: !settled && activeRun(run),
                  ),
            count: count,
            segment: segmentIndex,
            settled: settled,
            answer: [
              if (pressable && answerParts.isNotEmpty)
                GestureDetector(
                  behavior: HitTestBehavior.opaque,
                  onLongPress: () => showTurnActions(
                    context,
                    copy: copy,
                    canEdit: canEdit,
                    canRewind: canRewind,
                    onAction: (action) =>
                        onTurnAction(action, run['turn'] as String),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: answerParts,
                  ),
                )
              else
                ...answerParts,
            ],
            current: settled
                ? null
                : cards.isEmpty
                ? live
                : Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    children: cards,
                  ),
            phase: settled ? null : phase,
            waiting: settled ? null : waitingChildren,
          ),
        ]);
      }
      return Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (continuationMarker(run) case final marker?)
            Padding(
              key: ValueKey('continuation-${run['turn']}'),
              padding: const EdgeInsets.only(bottom: 8),
              child: ActivityText(
                continuationLabel(context, marker),
                active: false,
              ),
            ),
          ...body,
          PublicationDetails(
            key: ValueKey('publications-${run['turn']}'),
            calls: turnCalls,
            enabled: connected,
            load: widget.toolOutput,
            builder: (context, published) => Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                PublishedFiles(
                  key: ValueKey('files-${run['turn']}'),
                  files: publishedFiles(published, run['turn'] as String),
                  host: host,
                  worktree: worktree,
                  session: session['id'] as String?,
                  enabled: connected,
                  documents: _documents,
                ),
                PublishedArtifacts(
                  key: ValueKey('artifacts-${run['turn']}'),
                  artifacts: publishedArtifacts(
                    published,
                    run['turn'] as String,
                    session['id'] as String,
                    origin: run['origin'] as String?,
                  ),
                  host: host,
                  enabled: connected,
                  session: session['id'] as String,
                  actions: widget.artifactActions,
                  changes: widget.artifactChanges,
                ),
              ],
            ),
          ),
          if (!active &&
              !noticeTurn(run) &&
              !widget.sending &&
              latestTurn &&
              turnCalls.isNotEmpty)
            TurnChanges(
              key: ValueKey('changes-${run['turn']}'),
              host: host,
              canRestore: canRestore,
              session: session['id'] as String,
              turn: run['turn'] as String,
              worktree: worktree,
            ),
          for (final entry in rows.where((entry) => entry['author'] != 'user'))
            EntrySources(
              key: ValueKey('sources-${entry['id']}'),
              entry: entry,
              links: links(worktree),
            ),
          if (run['error'] != null)
            Padding(
              padding: const EdgeInsets.only(bottom: 12),
              child: SelectableText(
                key: PageStorageKey('run-error-${run['turn']}'),
                runFailure(run['error'], translate: context.tr),
                style: TextStyle(
                  fontSize: transcriptFontSize,
                  height: 1.7,
                  color: colors.error,
                ),
              ),
            ),
          if (!active && latestTurn)
            TurnActions(
              canEdit: canEdit,
              copy: copy,
              failed:
                  !noticeTurn(run) &&
                  ['failed', 'interrupted'].contains(run['status']),
              canRewind: canRewind,
              onAction: onTurnAction == null
                  ? null
                  : (action) => onTurnAction(action, run['turn'] as String),
            ),
        ],
      );
    }

    final older = widget.older;
    final inputs = (
      transcript,
      connected,
      host,
      _rolesSignature(host.snapshot['roles']),
      _childTargetsSignature(host.childTargets),
      canChangeHistory,
      widget.sending,
      onTurnAction != null,
      Theme.of(context),
      Localizations.localeOf(context),
    );
    if (inputs != _turnInputs || !mapEquals(session, _turnSession)) {
      _turnInputs = inputs;
      _turnSession = session;
      _turns.clear();
    }
    // Index 0 is the bottom of the reversed transcript.
    return VisualScope(
      child: CustomScrollView(
        controller: widget.controller,
        reverse: true,
        keyboardDismissBehavior: ScrollViewKeyboardDismissBehavior.onDrag,
        slivers: [
          SliverAlignEnd(
            sliver: SliverPadding(
              padding: widget.padding,
              sliver: _TranscriptSliverList(
                delegate: SliverChildBuilderDelegate(
                  (context, position) {
                    if (position >= runs.length) {
                      return older[position - runs.length];
                    }
                    final run = runs[runs.length - 1 - position];
                    return KeyedSubtree(
                      key: _TurnItemKey(run['turn'] as String),
                      child: RepaintBoundary(
                        child: KeyedSubtree(
                          key:
                              turnKey?.call(run['turn'] as String) ??
                              ValueKey(run['turn']),
                          child: _turns.putIfAbsent(
                            run['turn'],
                            () => turn(run),
                          ),
                        ),
                      ),
                    );
                  },
                  childCount: runs.length + older.length,
                  findChildIndexCallback: (key) {
                    if (key is _TurnItemKey) {
                      final position = transcript.positionOf(key.value);
                      return position == null
                          ? null
                          : runs.length - 1 - position;
                    }
                    final index = older.indexWhere((item) => item.key == key);
                    return index < 0 ? null : runs.length + index;
                  },
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }
}

class _TranscriptSliverList extends SliverList {
  const _TranscriptSliverList({required super.delegate});

  @override
  RenderSliverList createRenderObject(BuildContext context) =>
      _RenderTranscriptSliverList(
        childManager: context as SliverMultiBoxAdaptorElement,
      );
}

class _RenderTranscriptSliverList extends RenderSliverList {
  _RenderTranscriptSliverList({required super.childManager});

  @override
  void performLayout() {
    final first = firstChild;
    // The standard list walks back from its last layout. At offset zero an
    // entirely offscreen range can instead be rebuilt from the newest turn.
    if (constraints.scrollOffset == 0 &&
        first != null &&
        indexOf(first) > 0 &&
        (childScrollOffset(first) ?? 0) > constraints.remainingCacheExtent) {
      collectGarbage(childCount, 0);
    }
    super.performLayout();
  }
}

class _TurnItemKey extends ValueKey<String> {
  const _TurnItemKey(super.value);
}

/// A retry the transcript shows. The quiet first resend has no row and
/// leaves the turn's thinking or writing phase in place.
bool _shownRetry(Map<String, dynamic> data) =>
    data['type'] == 'model_retry' &&
    (data['fallback'] == true || (data['attempt'] ?? 0) != 0);

bool _modelRetry(Map<String, dynamic> part) =>
    part['kind'] == 'resource' && _shownRetry(object(part['data']));
