# Projects and sessions

Choose a host before adding a project. Project paths refer to that host's files,
so a remote project does not need a matching folder on your Desktop machine.

## Add a project

Use **Add project** and choose an existing folder on the selected host (in products
that assemble a Git module, such as [Sailry Code](https://github.com/sailry/sailry-code),
you can choose **Local** for an existing directory or **Clone** for a Git
repository). Enter the project name and path; cloning also needs a repository URL
and destination. For a remote project, select the remote host in the form.

Adding a project trusts that directory for Sailry's work. Project instructions
and tools can run code across its directory or worktrees.

## Work in a session

Choose **Create session** from the project's menu. Select a model in the composer
and describe your task. Sessions belong to the selected host and project
directory; opening another session does not move its files or execution to another
machine.

Use the session menu to rename, pin or archive a conversation. Archived sessions
remain on the project page and can be restored. **Delete session** permanently
removes that session and the sessions of its delegated Bots; stop active work before deleting.

Removing a project from the project list keeps its files and session history.
Stop active project work first; this is different from deleting a session or
removing a managed worktree.

## Use a Git worktree (Sailry Code)

When your product includes Sailry Code's Git and Worktree modules, use the
project's **Manage worktrees → New worktree** action for an isolated branch
checkout. Choose a starting ref, new branch and destination path. The repository
needs an existing commit. Open the worktree before creating the session that
should use it; each worktree has its own files and terminals.

Worktree removal keeps the Git branch but deletes the checkout directory.
Save and commit changes first, close its terminals, and resolve any sessions
that still reference it, including archived sessions. The main worktree cannot be removed.

## Bot notebooks and Squad templates

In Settings, open **Bots** and use **Bot memory** on a saved Bot to keep a
long-term note. Save edits independently of its instructions. Undo restores
the previous saved text, including an empty note, for up to 16 edits. A
concurrent edit keeps your draft available for comparison with the saved
revision. Notes are scoped to the Bot and its owner. The Node attaches the
note as quoted reference data to that Bot's model call. Other Squad members
receive their own notes. Shared conversation history contains no notebook text.

**Templates** in the Bots and Squads settings installs individual Bots or a
whole Squad in one action. The research Squad uses Explore and Research. The
delivery Squad includes implementation, review and test steps. Installation
reuses saved Bots with matching keys and keeps their models and instructions.

In a Squad's editor, choose the captain from its members. An existing Squad
without a saved captain uses its first member. Add, reorder or remove workflow
steps and select the Bot for each. Start with implementation, and set the
maximum number of rounds from 1 to 10. The default is 3 rounds. An empty
workflow keeps ordinary Squad execution.
