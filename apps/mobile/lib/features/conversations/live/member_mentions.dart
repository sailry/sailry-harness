import 'dart:math' as math;

import 'package:flutter/material.dart';

import '../../../runtime/json.dart' as json;
import '../../../runtime/session.dart' show CommandFailure;
import 'team.dart';

typedef _Mention = ({int start, Map<String, dynamic> ref});

String _token(Map<String, dynamic> ref) => '@${ref['label']}';
Object? _role(Map<String, dynamic> ref) =>
    json.object(json.object(ref['target'])['data'])['id'];

/// Keeps picked role IDs attached to their exact occurrence in editable text.
class MemberMentionInput extends TextEditingController {
  MemberMentionInput({super.text});

  List<_Mention> _mentions = [];

  List<Map<String, dynamic>> get references {
    final seen = <Object?>{};
    return [
      for (final mention in _mentions)
        if (seen.add(_role(mention.ref))) mention.ref,
    ];
  }

  List<Map<String, dynamic>> checkedReferences(
    List<Map<String, dynamic>> members,
  ) {
    final selected = references;
    for (final ref in selected) {
      final data = json.object(json.object(ref['target'])['data']);
      if (!members.any(
        (r) =>
            r['id'] == data['id'] && (r['revision'] ?? 1) == data['revision'],
      )) {
        throw const CommandFailure('conflict');
      }
    }
    return selected;
  }

  @override
  set value(TextEditingValue next) {
    final before = text;
    final after = next.text;
    if (_mentions.isNotEmpty && before != after) {
      var prefix = 0;
      while (prefix < before.length &&
          prefix < after.length &&
          before.codeUnitAt(prefix) == after.codeUnitAt(prefix)) {
        prefix++;
      }
      var suffix = 0;
      final shorter = math.min(before.length, after.length);
      while (suffix < shorter &&
          before.codeUnitAt(before.length - 1 - suffix) ==
              after.codeUnitAt(after.length - 1 - suffix)) {
        suffix++;
      }
      final delta = after.length - before.length;
      // Repeated text admits several edit locations. Use the caret to keep
      // the correct identity when two members share their display name.
      if (prefix + suffix > shorter) {
        if (next.selection.isCollapsed && next.selection.isValid) {
          prefix = math.min(
            prefix,
            math.max(shorter - suffix, next.selection.end - math.max(delta, 0)),
          );
        }
        suffix = shorter - prefix;
      }
      final end = before.length - suffix;
      _mentions = [
        for (final m in _mentions)
          if (m.start + _token(m.ref).length <= prefix)
            m
          else if (m.start >= end)
            (start: m.start + delta, ref: m.ref),
      ];
    }
    super.value = next;
  }

  ({int start, int end, String query})? get trigger {
    if (!selection.isCollapsed || !value.composing.isCollapsed) return null;
    final end = selection.isValid ? selection.end : text.length;
    if (end > text.length) return null;
    final before = text.substring(0, end);
    final at = before.lastIndexOf('@');
    if (at < 0 || at > 0 && before[at - 1].trim().isNotEmpty) return null;
    final query = before.substring(at + 1);
    if (query.contains(RegExp(r'\s'))) return null;
    return (start: at, end: end, query: query.toLowerCase());
  }

  void insertMember(Map<String, dynamic> role) {
    final at = trigger;
    if (at == null || json.text(role['name']).isEmpty) return;
    final ref = agentMentionReference(role);
    final token = _token(ref);
    final gap = at.end < text.length && text[at.end].trim().isEmpty;
    final next = text.replaceRange(at.start, at.end, gap ? token : '$token ');
    value = TextEditingValue(
      text: next,
      selection: TextSelection.collapsed(offset: at.start + token.length + 1),
    );
    _mentions.removeWhere((m) => m.start == at.start);
    _mentions.add((start: at.start, ref: ref));
    _mentions.sort((a, b) => a.start.compareTo(b.start));
    notifyListeners();
  }

  void removeReference(Map<String, dynamic> reference) {
    _mentions.removeWhere((m) => _role(m.ref) == _role(reference));
    notifyListeners();
  }

  void clearReferences() {
    _mentions.clear();
  }
}

class MemberMentionBar extends StatelessWidget {
  const MemberMentionBar({
    super.key,
    required this.input,
    required this.members,
    required this.enabled,
    this.multiple = true,
  });
  final MemberMentionInput input;
  final List<Map<String, dynamic>> members;
  final bool enabled;
  final bool multiple;

  @override
  Widget build(
    BuildContext context,
  ) => ValueListenableBuilder<TextEditingValue>(
    valueListenable: input,
    builder: (context, value, _) {
      final query = input.trigger?.query;
      final chosen = input.references;
      final suggestions = query == null || !multiple && chosen.isNotEmpty
          ? const <Map<String, dynamic>>[]
          : members.where(
              (role) =>
                  json.text(role['name']).toLowerCase().contains(query) ||
                  json.text(role['key']).toLowerCase().contains(query),
            );
      if (chosen.isEmpty && suggestions.isEmpty) return const SizedBox.shrink();
      return Padding(
        padding: const EdgeInsets.fromLTRB(12, 0, 12, 6),
        child: SingleChildScrollView(
          scrollDirection: Axis.horizontal,
          child: Row(
            spacing: 6,
            children: [
              for (final role in suggestions)
                ActionChip(
                  key: ValueKey('mention-member-${role['id']}'),
                  label: Text('@${json.text(role['name'])}'),
                  onPressed: enabled ? () => input.insertMember(role) : null,
                ),
              for (final ref in chosen)
                InputChip(
                  key: ValueKey('selected-mention-${_role(ref)}'),
                  label: Text(_token(ref)),
                  onDeleted: enabled ? () => input.removeReference(ref) : null,
                ),
            ],
          ),
        ),
      );
    },
  );
}
