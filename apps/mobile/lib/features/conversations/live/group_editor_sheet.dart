import 'dart:math';

import 'package:flutter/material.dart';

import '../../../l10n/strings.dart';
import '../../../runtime/json.dart';
import '../../../ui/identity_avatar.dart';
import '../../../ui/theme.dart';

/// Narrow-screen bottom sheet for creating or editing a coordinator-led group.
class GroupEditorSheet extends StatefulWidget {
  const GroupEditorSheet({
    super.key,
    required this.roles,
    required this.providers,
    required this.onSave,
    this.initial,
    this.draftId,
  });

  final List<Map<String, dynamic>> roles;
  final List<Map<String, dynamic>> providers;
  final Map<String, dynamic>? initial;
  final String? draftId;
  final Future<void> Function(Map<String, dynamic> team, int expectedRevision)
  onSave;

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
      for (var i = start; i < end; i++) bytes[i].toRadixString(16).padLeft(2, '0'),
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
    if (cleaned.isNotEmpty) return cleaned;
    return 'group-${_id.substring(0, 8)}';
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
    final selectedRoles = [
      for (final id in _members)
        ...widget.roles.where((role) => role['id'] == id),
    ];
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
            decoration: InputDecoration(
              labelText: context.tr('groupChatName'),
            ),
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
          Text(
            context.tr('groupChatMembers'),
            style: Theme.of(context).textTheme.titleSmall,
          ),
          const SizedBox(height: 6),
          Wrap(
            spacing: 8,
            runSpacing: 6,
            children: [
              for (final role in widget.roles)
                FilterChip(
                  key: ValueKey('group-member-chip-${role['id']}'),
                  avatar: IdentityAvatar(
                    identity: role,
                    fallback: 'bot',
                    size: 20,
                  ),
                  label: Text(text(role['name'])),
                  selected: _members.contains(text(role['id'])),
                  onSelected: _saving
                      ? null
                      : (_) => _toggleMember(text(role['id'])),
                ),
            ],
          ),
          if (selectedRoles.isNotEmpty) ...[
            const SizedBox(height: 14),
            Text(
              context.tr('groupChatCoordinator'),
              style: Theme.of(context).textTheme.titleSmall,
            ),
            const SizedBox(height: 6),
            Wrap(
              spacing: 8,
              runSpacing: 6,
              children: [
                for (final role in selectedRoles)
                  ChoiceChip(
                    key: ValueKey('group-lead-chip-${role['id']}'),
                    label: Text(text(role['name'])),
                    selected: _lead == text(role['id']),
                    onSelected: _saving
                        ? null
                        : (_) => setState(() {
                            _lead = text(role['id']);
                            _error = null;
                          }),
                  ),
              ],
            ),
          ],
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
          if (selectedRoles.isNotEmpty && models.isNotEmpty) ...[
            const SizedBox(height: 14),
            for (final role in selectedRoles)
              _memberModelRow(context, role, models),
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
        ],
      ),
    );
  }

  Widget _memberModelRow(
    BuildContext context,
    Map<String, dynamic> role,
    List<({String providerId, String providerName, String modelId})> models,
  ) {
    final roleId = text(role['id']);
    final current = _memberModels[roleId];
    final selectedKey = current == null
        ? ''
        : '${text(current['provider'])}:${text(current['model'])}';
    return Padding(
      padding: const EdgeInsets.only(bottom: 8),
      child: Row(
        children: [
          IdentityAvatar(identity: role, fallback: 'bot', size: 22),
          const SizedBox(width: 8),
          Expanded(
            child: Text(
              text(role['name']),
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
            ),
          ),
          const SizedBox(width: 8),
          DropdownButton<String>(
            key: ValueKey('group-member-model-$roleId'),
            value:
                models.any((m) => '${m.providerId}:${m.modelId}' == selectedKey)
                ? selectedKey
                : '',
            onChanged: _saving
                ? null
                : (value) {
                    setState(() {
                      if (value == null || value.isEmpty) {
                        _memberModels.remove(roleId);
                      } else {
                        final split = value.indexOf(':');
                        _memberModels[roleId] = {
                          'provider': value.substring(0, split),
                          'model': value.substring(split + 1),
                          'effort': null,
                        };
                      }
                    });
                  },
            items: [
              DropdownMenuItem(
                value: '',
                child: Text(context.tr('groupChatInheritBotModel')),
              ),
              for (final m in models)
                DropdownMenuItem(
                  value: '${m.providerId}:${m.modelId}',
                  child: Text(m.modelId),
                ),
            ],
          ),
        ],
      ),
    );
  }
}
