import 'dart:math';

import 'package:flutter/material.dart';

import '../../../l10n/strings.dart';
import '../../../runtime/json.dart';
import '../../../ui/identity_avatar.dart';
import '../../../ui/kit.dart';
import '../../../ui/theme.dart';
import 'model_controls.dart';

/// Narrow-screen bottom sheet for creating or editing a coordinator-led group.
class GroupEditorSheet extends StatefulWidget {
  const GroupEditorSheet({
    super.key,
    required this.roles,
    required this.providers,
    required this.onSave,
    this.onDelete,
    this.initial,
    this.draftId,
  });

  final List<Map<String, dynamic>> roles;
  final List<Map<String, dynamic>> providers;
  final Map<String, dynamic>? initial;
  final String? draftId;
  final Future<void> Function(Map<String, dynamic> team, int expectedRevision)
  onSave;
  final Future<void> Function(String id, int expectedRevision)? onDelete;

  @override
  State<GroupEditorSheet> createState() => _GroupEditorSheetState();
}

class _GroupEditorSheetState extends State<GroupEditorSheet> {
  late final String _id = _resolveInitialId();
  late final int _expectedRevision = number(
    widget.initial?['revision'],
  ).toInt();
  late final TextEditingController _name = TextEditingController(
    text: text(widget.initial?['name']),
  );
  late final TextEditingController _description = TextEditingController(
    text: text(widget.initial?['description']),
  );
  late final TextEditingController _instructions = TextEditingController(
    text: text(widget.initial?['instructions']),
  );
  late final List<String> _members = (widget.initial?['members'] as List? ?? [])
      .whereType<String>()
      .toList();
  late String? _lead = _initialLead();
  late final Map<String, Map<String, dynamic>> _memberModels =
      _initialMemberModels();
  bool _saving = false;
  String? _error;

  String _resolveInitialId() {
    final existing = text(widget.initial?['id']);
    if (existing.isNotEmpty) return existing;
    if (widget.draftId != null && widget.draftId!.isNotEmpty) {
      return widget.draftId!;
    }
    return _newUuidV4();
  }

  String? _initialLead() {
    final lead = text(widget.initial?['lead']);
    if (lead.isNotEmpty && _members.contains(lead)) return lead;
    if (_members.length == 1) return _members.first;
    return null;
  }

  Map<String, Map<String, dynamic>> _initialMemberModels() {
    final raw = object(widget.initial?['member_models']);
    return {
      for (final entry in raw.entries)
        if (_members.contains(entry.key) && entry.value is Map)
          entry.key: Map<String, dynamic>.from(entry.value as Map),
    };
  }

  static String _newUuidV4() {
    final rng = Random.secure();
    final bytes = List<int>.generate(16, (_) => rng.nextInt(256));
    bytes[6] = (bytes[6] & 0x0f) | 0x40;
    bytes[8] = (bytes[8] & 0x3f) | 0x80;
    String hex(int start, int end) => [
      for (var i = start; i < end; i++)
        bytes[i].toRadixString(16).padLeft(2, '0'),
    ].join();
    return '${hex(0, 4)}-${hex(4, 6)}-${hex(6, 8)}-${hex(8, 10)}-${hex(10, 16)}';
  }

  @override
  void dispose() {
    _name.dispose();
    _description.dispose();
    _instructions.dispose();
    super.dispose();
  }

  void _toggleMember(String roleId) {
    setState(() {
      _error = null;
      if (_members.contains(roleId)) {
        _members.remove(roleId);
        _memberModels.remove(roleId);
        if (_lead == roleId) {
          _lead = _members.length == 1 ? _members.first : null;
        }
      } else {
        _members.add(roleId);
        if (_members.length == 1) {
          _lead = roleId;
        }
      }
    });
  }

  bool get _needsCoordinator => _members.length > 1 && _lead == null;

  bool get _canSave =>
      !_saving &&
      _name.text.trim().isNotEmpty &&
      _members.isNotEmpty &&
      !_needsCoordinator;

  String _slug(String value) {
    final cleaned = value
        .trim()
        .toLowerCase()
        .replaceAll(RegExp(r'[^a-z0-9]+'), '-')
        .replaceAll(RegExp(r'^-+|-+$'), '');
    if (cleaned.isEmpty) return 'group-${_id.substring(0, 8)}';
    if (!RegExp(r'^[a-z]').hasMatch(cleaned) || cleaned == 'default') {
      return 'group-$cleaned';
    }
    return cleaned;
  }

  List<({String providerId, String providerName, String modelId})>
  get _availableModels {
    final out = <({String providerId, String providerName, String modelId})>[];
    for (final provider in widget.providers) {
      final pid = text(provider['id']);
      final pname = text(provider['name'], pid);
      for (final model in objects(provider['models'])) {
        final mid = text(model['id']);
        if (pid.isNotEmpty && mid.isNotEmpty) {
          out.add((providerId: pid, providerName: pname, modelId: mid));
        }
      }
    }
    return out;
  }

  Future<void> _submit() async {
    if (!_canSave) return;
    final lead = _lead ?? (_members.length == 1 ? _members.first : null);
    if (lead == null) {
      setState(() => _error = context.tr('groupChatCoordinatorRequired'));
      return;
    }
    setState(() {
      _saving = true;
      _error = null;
    });
    final payload = <String, dynamic>{
      'id': _id,
      'revision': _expectedRevision,
      'key': text(widget.initial?['key']).isNotEmpty
          ? text(widget.initial?['key'])
          : _slug(_name.text),
      'name': _name.text.trim(),
      'description': _description.text.trim(),
      'instructions': _instructions.text.trim(),
      'appearance': object(widget.initial?['appearance']).isNotEmpty
          ? object(widget.initial?['appearance'])
          : {'icon': 'profile', 'color': 'blue'},
      if (object(widget.initial?['model']).isNotEmpty)
        'model': Map<String, dynamic>.from(object(widget.initial?['model'])),
      'members': List<String>.from(_members),
      'lead': lead,
      if (_memberModels.isNotEmpty)
        'member_models': {
          for (final entry in _memberModels.entries)
            if (_members.contains(entry.key)) entry.key: entry.value,
        },
    };
    try {
      await widget.onSave(payload, _expectedRevision);
      if (mounted) Navigator.of(context).pop(true);
    } catch (error) {
      if (mounted) {
        setState(() {
          _saving = false;
          _error = error.toString();
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final colors = Theme.of(context).colorScheme;
    final models = _availableModels;
    return SingleChildScrollView(
      padding: EdgeInsets.only(
        bottom: MediaQuery.viewInsetsOf(context).bottom + 12,
      ),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          TextField(
            key: const ValueKey('group-name-field'),
            controller: _name,
            enabled: !_saving,
            decoration: InputDecoration(labelText: context.tr('groupChatName')),
            onChanged: (_) => setState(() {}),
          ),
          const SizedBox(height: 10),
          TextField(
            key: const ValueKey('group-description-field'),
            controller: _description,
            enabled: !_saving,
            decoration: InputDecoration(
              labelText: context.tr('groupChatDescription'),
            ),
          ),
          const SizedBox(height: 10),
          TextField(
            key: const ValueKey('group-instructions-field'),
            controller: _instructions,
            enabled: !_saving,
            minLines: 2,
            maxLines: 4,
            decoration: InputDecoration(
              labelText: context.tr('groupChatInstructions'),
            ),
          ),
          const SizedBox(height: 14),
          Row(
            children: [
              Text(
                context.tr('groupChatMembersAndLead'),
                style: Theme.of(context).textTheme.titleSmall,
              ),
              const Spacer(),
              Text(
                context
                    .tr('groupChatSelectedCount')
                    .replaceAll('{count}', '${_members.length}'),
                style: TextStyle(
                  fontSize: TypeScale.caption,
                  color: colors.onSurfaceVariant,
                ),
              ),
            ],
          ),
          const SizedBox(height: 8),
          Container(
            decoration: BoxDecoration(
              color: colors.surfaceContainerLow,
              borderRadius: BorderRadius.circular(14),
            ),
            clipBehavior: Clip.antiAlias,
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                for (var i = 0; i < widget.roles.length; i++) ...[
                  if (i > 0)
                    Divider(
                      height: 1,
                      thickness: .5,
                      indent: 48,
                      color: colors.outlineVariant.withValues(alpha: .4),
                    ),
                  _unifiedMemberRow(context, widget.roles[i], models),
                ],
              ],
            ),
          ),
          if (_needsCoordinator) ...[
            const SizedBox(height: 8),
            Text(
              context.tr('groupChatCoordinatorRequired'),
              key: const ValueKey('group-lead-required-error'),
              style: TextStyle(
                color: colors.error,
                fontSize: TypeScale.secondary,
              ),
            ),
          ],
          if (_error != null) ...[
            const SizedBox(height: 8),
            Text(
              _error!,
              style: TextStyle(
                color: colors.error,
                fontSize: TypeScale.secondary,
              ),
            ),
          ],
          const SizedBox(height: 16),
          FilledButton(
            key: const ValueKey('group-save-button'),
            onPressed: _canSave ? _submit : null,
            child: Text(context.tr('groupChatSave')),
          ),
          if (widget.initial != null && widget.onDelete != null) ...[
            const SizedBox(height: 10),
            OutlinedButton(
              key: const ValueKey('group-delete-button'),
              style: OutlinedButton.styleFrom(
                foregroundColor: colors.error,
                side: BorderSide(color: colors.error.withValues(alpha: .4)),
              ),
              onPressed: _saving ? null : _delete,
              child: Text(context.tr('delete')),
            ),
          ],
        ],
      ),
    );
  }

  Widget _unifiedMemberRow(
    BuildContext context,
    Map<String, dynamic> role,
    List<({String providerId, String providerName, String modelId})> models,
  ) {
    final roleId = text(role['id']);
    final selected = _members.contains(roleId);
    final isLead = selected && _lead == roleId;
    final current = _memberModels[roleId];
    final colors = Theme.of(context).colorScheme;

    String modelLabel() {
      if (current == null) return context.tr('groupChatInheritBotModel');
      final pid = text(current['provider']);
      final mid = text(current['model']);
      final provider = widget.providers
          .where((p) => p['id'] == pid)
          .firstOrNull;
      final def = objects(
        provider?['models'],
      ).where((m) => m['id'] == mid).firstOrNull;
      return '${text(def?['display_name'], mid)}${modelSpeedSuffix(current, context.tr)}';
    }

    Future<void> pickModel() async {
      final choice = await showAppSheet<Map<String, dynamic>>(
        context,
        context.tr('modelPicker'),
        scroll: false,
        child: ModelChoices(
          providers: widget.providers,
          selection: current ?? const {},
          inheritLabel: context.tr('groupChatInheritBotModel'),
        ),
      );
      if (choice == null || !mounted) return;
      setState(() {
        if (text(choice['model']).isEmpty) {
          _memberModels.remove(roleId);
        } else {
          final features = object(choice['features']);
          _memberModels[roleId] = {
            'provider': choice['provider'],
            'model': choice['model'],
            'effort': choice['effort'],
            if (features.isNotEmpty) 'features': features,
          };
        }
      });
    }

    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 8),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          Row(
            children: [
              Expanded(
                child: InkWell(
                  key: ValueKey('group-member-chip-$roleId'),
                  borderRadius: BorderRadius.circular(10),
                  onTap: _saving ? null : () => _toggleMember(roleId),
                  child: Padding(
                    padding: const EdgeInsets.symmetric(vertical: 2),
                    child: Row(
                      children: [
                        Container(
                          width: 20,
                          height: 20,
                          decoration: BoxDecoration(
                            shape: BoxShape.circle,
                            color: selected
                                ? colors.primary
                                : Colors.transparent,
                            border: Border.all(
                              color: selected
                                  ? colors.primary
                                  : colors.onSurfaceVariant.withValues(
                                      alpha: .45,
                                    ),
                              width: 1.5,
                            ),
                          ),
                          child: selected
                              ? Icon(
                                  Icons.check_rounded,
                                  size: 14,
                                  color: colors.onPrimary,
                                )
                              : null,
                        ),
                        const SizedBox(width: 10),
                        IdentityAvatar(
                          identity: role,
                          fallback: 'bot',
                          size: 28,
                        ),
                        const SizedBox(width: 10),
                        Expanded(
                          child: Text(
                            text(role['name']),
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                              fontSize: TypeScale.body,
                              fontWeight: selected
                                  ? FontWeight.w600
                                  : FontWeight.w400,
                              color: selected
                                  ? colors.onSurface
                                  : colors.onSurfaceVariant,
                            ),
                          ),
                        ),
                      ],
                    ),
                  ),
                ),
              ),
              if (selected) ...[
                const SizedBox(width: 8),
                Material(
                  color: isLead
                      ? colors.primary.withValues(alpha: .16)
                      : colors.surfaceContainerHigh,
                  borderRadius: BorderRadius.circular(99),
                  clipBehavior: Clip.antiAlias,
                  child: InkWell(
                    key: ValueKey('group-lead-chip-$roleId'),
                    onTap: _saving
                        ? null
                        : () => setState(() {
                            _lead = roleId;
                            _error = null;
                          }),
                    child: Padding(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 10,
                        vertical: 4,
                      ),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        spacing: 4,
                        children: [
                          if (isLead)
                            Icon(
                              Icons.star_rounded,
                              size: 13,
                              color: colors.primary,
                            ),
                          Text(
                            isLead
                                ? context.tr('groupChatCoordinator')
                                : context.tr('groupChatSetLead'),
                            style: TextStyle(
                              fontSize: TypeScale.caption,
                              fontWeight: isLead
                                  ? FontWeight.w600
                                  : FontWeight.w400,
                              color: isLead
                                  ? colors.primary
                                  : colors.onSurfaceVariant,
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
              ],
            ],
          ),
          if (selected && models.isNotEmpty)
            Padding(
              padding: const EdgeInsets.only(left: 30, top: 6),
              child: Align(
                alignment: Alignment.centerLeft,
                child: Material(
                  color: colors.surfaceContainerHigh,
                  borderRadius: BorderRadius.circular(8),
                  clipBehavior: Clip.antiAlias,
                  child: InkWell(
                    key: ValueKey('group-member-model-$roleId'),
                    onTap: _saving ? null : pickModel,
                    child: Padding(
                      padding: const EdgeInsets.symmetric(
                        horizontal: 9,
                        vertical: 4,
                      ),
                      child: Row(
                        mainAxisSize: MainAxisSize.min,
                        spacing: 4,
                        children: [
                          Flexible(
                            child: Text(
                              modelLabel(),
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: TextStyle(
                                fontSize: TypeScale.caption,
                                color: current == null
                                    ? colors.onSurfaceVariant
                                    : colors.onSurface,
                              ),
                            ),
                          ),
                          AppIcon(
                            'chevron',
                            size: 11,
                            color: colors.onSurfaceVariant,
                          ),
                        ],
                      ),
                    ),
                  ),
                ),
              ),
            ),
        ],
      ),
    );
  }

  Future<void> _delete() async {
    final onDelete = widget.onDelete;
    if (onDelete == null || _saving) return;
    setState(() {
      _saving = true;
      _error = null;
    });
    try {
      await onDelete(_id, _expectedRevision);
      if (mounted) Navigator.of(context).pop(true);
    } catch (error) {
      if (mounted) {
        setState(() {
          _saving = false;
          _error = error.toString();
        });
      }
    }
  }
}
