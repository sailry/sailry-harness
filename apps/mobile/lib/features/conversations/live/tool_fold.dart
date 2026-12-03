import 'dart:convert';

import 'package:flutter/material.dart';

import '../../../l10n/strings.dart';
import '../../../runtime/json.dart';
import 'tool_display.dart';
import 'tool_heading.dart';
import 'tool_row.dart';

/// What a call did, for a turn's summary, as the desktop's concise row sums
/// it: files and folders count once however often they were read, searches,
/// commands and other tools each time.
enum _Kind { read, search, list, command, other }

_Kind _kindOf(Map<String, dynamic> call) => switch (call['name']) {
  'read_file' || 'read_skill_resource' => _Kind.read,
  'search_files' => _Kind.search,
  'list_directory' => _Kind.list,
  _ when commandTool(call, null) => _Kind.command,
  _ => _Kind.other,
};

String _detail(Map<String, dynamic> call) =>
    text(object(object(call['row'])['detail'])['text']);

/// A tool's identity: its name and the label and icon its row declares, so
/// calls of one tool share a row whatever their inputs.
String toolKey(Map<String, dynamic> call) {
  final row = object(call['row']);
  return jsonEncode([call['name'], row['label'], row['icon']]);
}

/// A turn's work in a line, as the desktop's concise row: its state's word
/// ([label]) and what it did ([detail]), as "Explored" and "Read files: 5,
/// searches: 3". [busy] is a turn still working.
({String label, String detail}) toolSummary(
  BuildContext context,
  List<Map<String, dynamic>> calls, {
  required bool busy,
}) {
  final order = <String>[];
  final counts = <String, int>{};
  final firsts = <String, Map<String, dynamic>>{};
  final seen = <String>{};
  var explore = true;
  for (final call in calls) {
    final kind = _kindOf(call);
    final key = kind == _Kind.other ? toolKey(call) : kind.name;
    if (kind == _Kind.command || kind == _Kind.other) explore = false;
    if (!counts.containsKey(key)) {
      order.add(key);
      counts[key] = 0;
      firsts[key] = call;
    }
    if (kind == _Kind.read || kind == _Kind.list) {
      if (!seen.add('$key\x00${_detail(call)}')) continue;
    }
    counts[key] = counts[key]! + 1;
  }
  final parts = [
    for (final key in order)
      switch (_kindOf(firsts[key]!)) {
        _Kind.read => _count(context, 'conversationSummaryRead', counts[key]!),
        _Kind.search => _count(
          context,
          'conversationSummarySearch',
          counts[key]!,
        ),
        _Kind.list => _count(context, 'conversationSummaryList', counts[key]!),
        _Kind.command => _count(
          context,
          'conversationSummaryCommand',
          counts[key]!,
        ),
        _Kind.other =>
          counts[key]! > 1
              ? context
                    .tr('conversationSummaryOther')
                    .replaceAll('{label}', toolTitle(context, firsts[key]!))
                    .replaceAll('{count}', '${counts[key]}')
              : toolTitle(context, firsts[key]!),
      },
  ];
  final label = switch ((explore, busy)) {
    (true, true) => 'conversationExploring',
    (true, false) => 'conversationExplored',
    (false, true) => 'conversationWorking',
    (false, false) => 'conversationWorked',
  };
  return (
    label: context.tr(label),
    detail: parts.join(context.tr('conversationSummarySeparator')),
  );
}

String _count(BuildContext context, String key, int count) =>
    context.tr(key).replaceAll('{count}', '$count');

/// Folds a turn's steps by tool, as the desktop's detail rows do: each tool
/// is one row, in the order it first ran, naming its latest call and
/// counting the rest, which opens onto every call's own row. A step without
/// a call in [calls] (a child, a progress card, a pending decision) keeps
/// its own place.
List<Widget> foldToolSteps(
  List<Widget> steps,
  List<Map<String, dynamic>?> calls, {
  required Object turn,
}) {
  final groups = <String, List<int>>{};
  for (final (index, call) in calls.indexed) {
    if (call != null) (groups[toolKey(call)] ??= []).add(index);
  }
  final folded = <Widget>[];
  for (final (index, call) in calls.indexed) {
    if (call == null) {
      folded.add(steps[index]);
      continue;
    }
    final group = groups[toolKey(call)]!;
    if (group.first != index) continue;
    folded.add(
      group.length == 1
          ? steps[index]
          : ToolKindGroup(
              key: ValueKey(('tool-kind', turn, call['id'] ?? index)),
              calls: [for (final at in group) calls[at]!],
              children: [for (final at in group) steps[at]],
            ),
    );
  }
  return folded;
}

/// A tool's row of several calls: its latest call, running while any runs,
/// failed when any failed, with "×N" after its label for its distinct
/// inputs. It opens onto every call's own row, and keeps that in the
/// route's [PageStorage] as [StepDisclosure] does.
class ToolKindGroup extends StatefulWidget {
  const ToolKindGroup({super.key, required this.calls, required this.children});

  final List<Map<String, dynamic>> calls;
  final List<Widget> children;

  @override
  State<ToolKindGroup> createState() => _ToolKindGroupState();
}

class _ToolKindGroupState extends State<ToolKindGroup> {
  final _controller = ExpansibleController();

  Object? get _storage =>
      widget.key == null ? null : (ToolKindGroup, widget.key);

  @override
  void initState() {
    super.initState();
    final storage = _storage;
    if (storage != null &&
        PageStorage.maybeOf(context)?.readState(context, identifier: storage) ==
            true) {
      _controller.expand();
    }
    _controller.addListener(_store);
  }

  void _store() {
    final storage = _storage;
    if (storage == null) return;
    PageStorage.maybeOf(
      context,
    )?.writeState(context, _controller.isExpanded, identifier: storage);
  }

  @override
  void dispose() {
    _controller.removeListener(_store);
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final calls = widget.calls;
    final latest = calls.last;
    final inputs = {for (final call in calls) _detail(call)}.length;
    final running = calls.any(
      (call) => object(call['row'])['running'] == true && !pendingTool(call),
    );
    final failed = calls.any(
      (call) => call['state'] != 'running' && toolFailed(call),
    );
    final detail = _detail(latest);
    final title = toolTitle(context, latest);
    return Expansible(
      controller: _controller,
      headerBuilder: (context, animation) => Semantics(
        button: true,
        expanded: _controller.isExpanded,
        child: ToolRow(
          leading: (color) => toolIcon(latest, color),
          label: inputs > 1 ? '$title ×$inputs' : title,
          detail: commandTool(latest, null)
              ? detail.split('\n').first
              : detail.isEmpty
              ? null
              : detail,
          tone: failed ? RowTone.failed : RowTone.normal,
          running: running,
          disclosure: animation.drive(Tween(begin: 0.0, end: .25)),
          onTap: _controller.toggle,
        ),
      ),
      bodyBuilder: (context, animation) => _controller.isExpanded
          ? RowBranch(children: [LinkedRows(children: widget.children)])
          : const SizedBox.shrink(),
    );
  }
}

/// Rows joined, each after the first, to the one above by a short line
/// between their icons, as the desktop's tool rows are.
class LinkedRows extends StatelessWidget {
  const LinkedRows({super.key, required this.children});

  final List<Widget> children;

  /// A [ToolRow] is 32 high with its 16 icon in the middle: the line runs
  /// from 2 under the icon above to 2 over this one's.
  static const _iconInset = 8.0;

  @override
  Widget build(BuildContext context) {
    final line = Theme.of(context).colorScheme.onSurface.withValues(alpha: .14);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        for (final (index, child) in children.indexed)
          index == 0
              ? child
              : Stack(
                  clipBehavior: Clip.none,
                  children: [
                    child,
                    Positioned(
                      left: 7.5,
                      top: -_iconInset + 2,
                      width: 1,
                      height: 2 * _iconInset - 4,
                      child: IgnorePointer(child: ColoredBox(color: line)),
                    ),
                  ],
                ),
      ],
    );
  }
}
