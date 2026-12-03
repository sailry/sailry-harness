import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sailry_mobile/features/conversations/live/creation_draft.dart';
import 'package:sailry_mobile/features/conversations/live/group_editor_sheet.dart';
import 'package:sailry_mobile/features/conversations/live/member_mentions.dart';
import 'package:sailry_mobile/features/conversations/live/role_editor_sheet.dart';
import 'package:sailry_mobile/features/conversations/live/team.dart';
import 'package:sailry_mobile/features/conversations/live/timeline.dart';
import 'package:sailry_mobile/features/conversations/live/transcript_index.dart';
import 'package:sailry_mobile/features/conversations/live/turn_draft.dart';
import 'package:sailry_mobile/l10n/generated/app_localizations.dart';
import 'package:sailry_mobile/runtime/session.dart';

import 'support/drafts.dart';
import 'package:sailry_mobile/ui/identity_avatar.dart';

Widget _wrap(Widget child, {Locale locale = const Locale('en')}) => MaterialApp(
  locale: locale,
  localizationsDelegates: AppLocalizations.localizationsDelegates,
  supportedLocales: AppLocalizations.supportedLocales,
  theme: ThemeData.dark(),
  home: Scaffold(body: child),
);

void main() {
  const alice = {
    'id': 'role-alice',
    'revision': 2,
    'key': 'alice',
    'name': 'Alice',
    'appearance': {'icon': 'fox', 'color': 'orange'},
    'model': {'provider': 'p1', 'model': 'm-alice', 'effort': null},
  };
  const bob = {
    'id': 'role-bob',
    'revision': 1,
    'key': 'bob',
    'name': 'Bob',
    'appearance': {'icon': 'owl', 'color': 'blue'},
    'model': {'provider': 'p1', 'model': 'm-bob', 'effort': null},
  };
  const providers = [
    {
      'id': 'p1',
      'name': 'Provider 1',
      'models': [
        {'id': 'm-alice'},
        {'id': 'm-bob'},
        {'id': 'm-override'},
      ],
    },
  ];

  testWidgets(
    'editing a role preserves its desktop portrait and model choices',
    (tester) async {
      const model = {
        'provider': 'p1',
        'model': 'm-alice',
        'effort': 'high',
        'features': {'speed': 'fast'},
      };
      const appearance = {'icon': 'fox', 'color': 'orange'};
      Map<String, dynamic>? saved;
      await tester.pumpWidget(
        _wrap(
          RoleEditorSheet(
            initial: {...alice, 'model': model, 'appearance': appearance},
            providers: const [],
            onSave: (role, revision) async {
              expect(revision, 2);
              saved = role;
            },
          ),
        ),
      );
      await tester.enterText(
        find.byKey(const ValueKey('role-name-input')),
        'Renamed',
      );
      final save = find.byKey(const ValueKey('role-save-button'));
      expect(
        find.descendant(of: save, matching: find.text('Save')),
        findsOneWidget,
      );
      await tester.ensureVisible(save);
      await tester.pumpAndSettle();
      await tester.tap(save);
      await tester.pumpAndSettle();
      expect(saved?['name'], 'Renamed');
      expect(saved?['model'], model);
      expect(saved?['appearance'], appearance);
    },
  );

  test('SessionTeam parses lead, member_models, and liveMembers', () {
    final team = {
      'id': 'team-dev',
      'revision': 4,
      'name': 'Dev Group',
      'members': ['role-alice', 'role-bob'],
      'lead': 'role-alice',
      'member_models': {
        'role-bob': {'provider': 'p1', 'model': 'm-override', 'effort': null},
      },
    };
    final session = {
      'id': 'sess-1',
      'revision': 1,
      'roles': {
        'execution': 'team',
        'team': {'id': 'team-dev', 'revision': 4},
        'profiles': [alice],
        'models': {},
      },
    };
    final state = SessionTeam(
      session,
      [team],
      catalog: [alice, bob],
      providers: providers,
    );
    expect(state.lead, 'role-alice');
    expect(state.liveMembers.map((r) => r['id']).toList(), [
      'role-alice',
      'role-bob',
    ]);
    expect(state.model(bob)?['model'], 'm-override');
    expect(state.model(alice)?['model'], 'm-alice');
    expect(agentMentionReference(bob), {
      'label': 'Bob',
      'target': {
        'kind': 'agent',
        'data': {'id': 'role-bob', 'revision': 1},
      },
    });
  });

  testWidgets(
    'GroupEditorSheet requires coordinator on removal and submits put_team',
    (tester) async {
      final saved = <({Map<String, dynamic> team, int revision})>[];
      await tester.pumpWidget(
        _wrap(
          GroupEditorSheet(
            roles: const [alice, bob],
            providers: providers,
            draftId: 'draft-group-id-1',
            onSave: (team, revision) async {
              saved.add((team: team, revision: revision));
            },
          ),
        ),
      );
      await tester.pumpAndSettle();

      await tester.enterText(
        find.byKey(const ValueKey('group-name-field')),
        'Platform Group',
      );
      await tester.tap(
        find.byKey(const ValueKey('group-member-chip-role-alice')),
      );
      await tester.tap(
        find.byKey(const ValueKey('group-member-chip-role-bob')),
      );
      await tester.pumpAndSettle();

      await tester.tap(find.byKey(const ValueKey('group-save-button')));
      await tester.pumpAndSettle();

      expect(saved, hasLength(1));
      expect(saved.first.revision, 0);
      expect(saved.first.team['id'], 'draft-group-id-1');
      expect(saved.first.team['name'], 'Platform Group');
      expect(saved.first.team['lead'], 'role-alice');
      expect(saved.first.team['members'], ['role-alice', 'role-bob']);
      expect(
        (saved.first.team['appearance'] as Map<String, dynamic>)['icon'],
        'profile',
      );
    },
  );

  testWidgets(
    'GroupEditorSheet preserves existing group-level model on rename',
    (tester) async {
      final saved = <({Map<String, dynamic> team, int revision})>[];
      await tester.pumpWidget(
        _wrap(
          GroupEditorSheet(
            roles: const [alice, bob],
            providers: providers,
            initial: const {
              'id': 'team-legacy',
              'revision': 4,
              'key': 'legacy',
              'name': 'Old Name',
              'members': ['role-alice'],
              'lead': 'role-alice',
              'model': {'provider': 'p1', 'model': 'm1'},
            },
            onSave: (team, revision) async {
              saved.add((team: team, revision: revision));
            },
          ),
        ),
      );
      await tester.pumpAndSettle();

      await tester.enterText(
        find.byKey(const ValueKey('group-name-field')),
        'Renamed Group',
      );
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const ValueKey('group-save-button')));
      await tester.pumpAndSettle();

      expect(saved, hasLength(1));
      expect(saved.first.team['name'], 'Renamed Group');
      expect(saved.first.team['model'], {'provider': 'p1', 'model': 'm1'});
    },
  );

  testWidgets(
    'GroupEditorSheet blocks save if coordinator removed with >1 member left',
    (tester) async {
      const carol = {
        'id': 'role-carol',
        'revision': 1,
        'key': 'carol',
        'name': 'Carol',
      };
      await tester.pumpWidget(
        _wrap(
          GroupEditorSheet(
            roles: const [alice, bob, carol],
            providers: providers,
            initial: const {
              'id': 'team-1',
              'revision': 2,
              'key': 'eng',
              'name': 'Eng',
              'members': ['role-alice', 'role-bob', 'role-carol'],
              'lead': 'role-alice',
            },
            onSave: (_, _) async {},
          ),
        ),
      );
      await tester.pumpAndSettle();

      await tester.tap(
        find.byKey(const ValueKey('group-member-chip-role-alice')),
      );
      await tester.pumpAndSettle();

      expect(
        find.byKey(const ValueKey('group-lead-required-error')),
        findsOneWidget,
      );
      final saveButton = tester.widget<FilledButton>(
        find.byKey(const ValueKey('group-save-button')),
      );
      expect(saveButton.onPressed, isNull);

      await tester.tap(find.byKey(const ValueKey('group-lead-chip-role-bob')));
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('group-lead-required-error')),
        findsNothing,
      );
    },
  );

  testWidgets(
    'leadless directory groups and project teams route different mentions',
    (tester) async {
      final team = {
        'id': 'team-1',
        'members': ['role-alice', 'role-bob'],
      };
      final roles = {
        'execution': 'team',
        'team': {'id': 'team-1'},
        'profiles': [alice],
      };
      final group = SessionTeam(
        {
          'association': {'id': 'team-1'},
          'roles': roles,
        },
        [team],
        catalog: [alice, bob],
      );
      final project = SessionTeam(
        {'project': 'project-1', 'roles': roles},
        [team],
        catalog: [alice, bob],
      );
      final host = HostConnection.test(
        id: 'node-1',
        label: 'Local',
        command: (_, _) async => fail('Stale member mention was sent'),
      );
      addTearDown(host.dispose);
      final draft = TurnDraft(host: host, session: 'session');
      addTearDown(draft.dispose);
      Widget picker(SessionTeam roster) => _wrap(
        MemberMentionBar(
          input: draft.input,
          members: roster.mentionMembers(directory: roster.directoryGroup),
          multiple: roster.directoryGroup,
          enabled: true,
        ),
      );
      draft.input.text = '@';
      await tester.pumpWidget(picker(group));
      expect(find.byType(ActionChip), findsNothing);
      await tester.pumpWidget(picker(project));
      expect(find.byType(ActionChip), findsOneWidget);
      await tester.tap(find.byKey(const ValueKey('mention-member-role-alice')));
      draft.input.text += '@';
      await tester.pump();
      expect(find.byType(ActionChip), findsNothing);
      await tester.pumpWidget(picker(group));
      await expectLater(
        draft.send(1, mentionTeam: group),
        throwsA(isA<CommandFailure>()),
      );
      expect(draft.references, [agentMentionReference(alice)]);
      expect(draft.input.text, '@Alice @');
      await tester.pumpWidget(const SizedBox());
    },
  );

  test('TurnDraft sends structured agent mention references', () async {
    final sent = <({String kind, Map<String, dynamic> data})>[];
    final host = HostConnection.test(
      id: 'node-1',
      label: 'Local',
      snapshot: {
        'roles': [alice, bob],
      },
      command: (kind, data) async {
        sent.add((kind: kind, data: data ?? const {}));
        return {
          'data': {'id': 'turn-1'},
        };
      },
    );
    addTearDown(host.dispose);

    final draft = TurnDraft(host: host, session: 'sess-1');
    draft.input.text = '@Bo';
    draft.input.insertMember(bob);
    draft.input.text += 'check API';

    await draft.send(3);

    expect(sent, hasLength(1));
    expect(sent.first.kind, 'submit_turn');
    final message = sent.first.data['message'] as Map<String, dynamic>;
    expect(message['references'], [agentMentionReference(bob)]);
    expect(draft.references, isEmpty);
    draft.dispose();
  });

  testWidgets(
    'group mention picker queues visible members in text order while busy',
    (tester) async {
      final sent = <({String kind, Map<String, dynamic> data})>[];
      final host = HostConnection.test(
        id: 'node-1',
        label: 'Local',
        command: (kind, data) async {
          sent.add((kind: kind, data: data ?? const {}));
          return {
            'data': {'id': 'turn-1'},
          };
        },
      );
      addTearDown(host.dispose);
      final draft = TurnDraft(host: host, session: 'group-1');
      await tester.pumpWidget(
        _wrap(
          MemberMentionBar(
            input: draft.input,
            members: [alice, bob],
            enabled: true,
          ),
        ),
      );
      draft.input.text = '@Bo';
      await tester.pump();
      await tester.tap(find.byKey(const ValueKey('mention-member-role-bob')));
      await tester.pump();
      draft.input.value = TextEditingValue(
        text: '@Al ${draft.input.text}',
        selection: const TextSelection.collapsed(offset: 3),
      );
      await tester.pump();
      await tester.tap(find.byKey(const ValueKey('mention-member-role-alice')));
      await tester.pump();
      expect(draft.references, [
        agentMentionReference(alice),
        agentMentionReference(bob),
      ]);
      await draft.send(4, recipient: (turn: 'previous', revision: 2));
      expect(sent.single.kind, 'queue_turn');
      expect(sent.single.data, {
        'session': 'group-1',
        'expected_revision': 4,
        'auto_start': true,
        'message': {
          'text': '@Alice @Bob ',
          'attachments': [],
          'references': [
            agentMentionReference(alice),
            agentMentionReference(bob),
          ],
        },
      });
      draft.input.text = '@Al';
      draft.input.insertMember(alice);
      await draft.send(5, busy: true);
      expect(sent.last.kind, 'queue_turn');
      expect(sent.last.data['auto_start'], isTrue);
      await tester.pumpWidget(const SizedBox());
      draft.dispose();
    },
  );

  test(
    'TurnDraft.check clears Bot mention reference after disconnect recovery',
    () async {
      final connection = RecoveryConnection()
        ..result = {
          'data': {'id': 'turn-recovered'},
        };
      final host = HostConnection.test(
        id: 'node-1',
        label: 'Local',
        connection: connection,
        snapshot: {
          'roles': [alice, bob],
        },
        command: (kind, data) async {
          throw const CommandFailure(
            'outcome_unknown',
            request: '{"id":"req-1"}',
          );
        },
      );
      addTearDown(host.dispose);

      final draft = TurnDraft(host: host, session: 'sess-1');
      draft.input.text = '@Bo';
      draft.input.insertMember(bob);
      draft.input.text += 'check API';

      await expectLater(draft.send(3), throwsA(isA<CommandFailure>()));
      expect(draft.references, hasLength(1));

      final recovered = await draft.check();
      expect(recovered, isTrue);
      expect(draft.input.text, isEmpty);
      expect(draft.references, isEmpty);
      draft.dispose();
    },
  );

  test(
    'CreationDraft sends group association and omits session models',
    () async {
      final sent = <({String kind, Map<String, dynamic> data})>[];
      final group = {
        'id': 'team-1',
        'revision': 2,
        'key': 'ops',
        'name': 'Ops',
        'members': ['role-alice', 'role-bob'],
        'lead': 'role-alice',
      };
      final host = HostConnection.test(
        id: 'node-1',
        label: 'Local',
        snapshot: {
          'providers': [
            {
              'id': 'p1',
              'name': 'OpenAI',
              'enabled': true,
              'models': [
                {'id': 'm1', 'default_effort': 'default'},
              ],
            },
          ],
          'roles': [alice, bob],
          'teams': [group],
        },
        command: (kind, data) async {
          sent.add((kind: kind, data: data ?? const {}));
          if (kind == 'start_session') {
            return {
              'kind': 'queued_turn',
              'data': {'id': 'turn-1', 'session': 'sess-group', 'revision': 1},
            };
          }
          return {
            'kind': 'session',
            'data': {'id': 'sess-group', 'revision': 1},
          };
        },
      );
      addTearDown(host.dispose);

      final draft = CreationDraft(host);
      draft.selectTeam(group);
      final assoc = {
        'namespace': 'example-product',
        'kind': 'group_chat',
        'id': 'team-1',
        'directory': 'team',
      };
      draft.input.text = '@Bo';
      draft.input.insertMember(bob);
      draft.input.text += '@Al';
      draft.input.insertMember(alice);
      await draft.send(message: draft.input.text, association: assoc);

      expect(sent.where((item) => item.kind == 'start_session'), hasLength(1));
      final start = sent.firstWhere((item) => item.kind == 'start_session');
      expect(start.data['association'], assoc);
      expect(start.data['message']['references'], [
        agentMentionReference(bob),
        agentMentionReference(alice),
      ]);
      expect(start.data.containsKey('models'), isFalse);
      draft.dispose();
    },
  );

  testWidgets(
    'LiveTimeline resolves speaker avatar by speaker_role after rename',
    (tester) async {
      final renamedAlice = {
        'id': 'role-alice',
        'revision': 3,
        'name': 'Alice Renamed',
        'appearance': {'icon': 'fox', 'color': 'orange'},
      };
      final host = HostConnection.test(
        id: 'node-1',
        label: 'Local',
        snapshot: {
          'roles': [renamedAlice],
        },
        command: (kind, _) async => fail('Unexpected command: $kind'),
      );
      final scroll = ScrollController();
      addTearDown(host.dispose);
      addTearDown(scroll.dispose);

      final view = {
        'connected': true,
        'timeline': ['t1'],
        'snapshot': {
          'page': {
            'runs': [
              {'turn': 't1', 'sequence': 1, 'status': 'completed'},
            ],
            'entries': [
              {
                'id': 'u1',
                'sequence': 1,
                'turn': 't1',
                'author': 'user',
                'parts': [
                  {'kind': 'text', 'data': 'Hi'},
                ],
              },
              {
                'id': 'a1',
                'sequence': 2,
                'turn': 't1',
                'author': 'assistant',
                'speaker': 'Old Alice Name',
                'speaker_role': 'role-alice',
                'parts': [
                  {'kind': 'text', 'data': 'Delivery complete'},
                ],
              },
            ],
          },
        },
        'segments': {
          't1': [
            {
              'inputs': [],
              'rows': [
                {
                  'source': {'entry': 'a1', 'index': 0},
                  'part': {'kind': 'text', 'data': 'Delivery complete'},
                  'work': false,
                  'text_offset': 0,
                  'text_last': true,
                },
              ],
            },
          ],
        },
      };
      await tester.pumpWidget(
        _wrap(
          LiveTimeline(
            transcript: TranscriptIndex(view),
            connected: true,
            controller: scroll,
            padding: EdgeInsets.zero,
            session: const {'id': 'sess-1', 'revision': 1},
            host: host,
            command: (_, _) async => const {},
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('Old Alice Name'), findsOneWidget);
      final avatarFinder = find.byKey(
        const ValueKey('speaker-avatar-role-alice'),
      );
      expect(avatarFinder, findsOneWidget);
      final avatar = tester.widget<IdentityAvatar>(avatarFinder);
      expect(avatar.identity?['id'], 'role-alice');
      expect((avatar.identity?['appearance'] as Map?)?['icon'], 'fox');
    },
  );

  test(
    'TurnDraft preserves follow-up @member mentions edited while send settles',
    () async {
      final gate = Completer<Map<String, dynamic>>();
      final sent = <({String kind, Map<String, dynamic> data})>[];
      final host = HostConnection.test(
        id: 'node-1',
        label: 'Local',
        snapshot: {
          'providers': providers,
          'roles': [alice, bob],
        },
        command: (kind, data) {
          sent.add((kind: kind, data: data ?? const {}));
          if (sent.length == 1) return gate.future;
          return Future.value({
            'kind': 'queued_turn',
            'data': {'id': 'turn-2', 'session': 'sess-1', 'revision': 2},
          });
        },
      );
      addTearDown(host.dispose);

      final draft = TurnDraft(host: host, session: 'sess-1');
      addTearDown(draft.dispose);

      draft.input.text = '@Al';
      draft.input.insertMember(alice);
      draft.input.text += 'first message';
      final firstSend = draft.send(1);

      // While admission is pending, compose a follow-up mentioning Alice again.
      draft.input.clear();
      draft.input.text = '@Al';
      draft.input.insertMember(alice);
      draft.input.text += 'follow-up';

      gate.complete({
        'kind': 'queued_turn',
        'data': {'id': 'turn-1', 'session': 'sess-1', 'revision': 1},
      });
      await firstSend;

      expect(draft.input.text, '@Alice follow-up');
      expect(draft.references, [agentMentionReference(alice)]);
    },
  );
}
