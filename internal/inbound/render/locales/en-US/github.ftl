github-open = Open on GitHub

github-ping = Connected to { $target }. Its events will appear here.

github-push = { $user } pushed { $count ->
        [one] a commit
       *[other] { $count } commits
    } to { $branch } in { $repo }
github-push-forced = { $user } force-pushed { $count ->
        [one] a commit
       *[other] { $count } commits
    } to { $branch } in { $repo }
github-push-created = { $user } created the branch { $branch } in { $repo }
github-push-deleted = { $user } deleted the branch { $branch } in { $repo }
github-push-more = + { $count } more
github-push-compare = Compare changes

github-pr-opened = { $user } opened the pull request { $pr } in { $repo }
github-pr-closed = { $user } closed the pull request { $pr } in { $repo }
github-pr-merged = { $user } merged the pull request { $pr } in { $repo }
github-pr-reopened = { $user } reopened the pull request { $pr } in { $repo }
github-pr-edited = { $user } edited the pull request { $pr } in { $repo }
github-pr-ready = { $user } marked the pull request { $pr } in { $repo } as ready for review
github-pr-draft = { $user } turned the pull request { $pr } in { $repo } back into a draft
github-pr-pushed = { $user } pushed to the pull request { $pr } in { $repo }
github-pr-branches = { $head } into { $base }
github-pr-view = View pull request

github-issue-opened = { $user } opened the issue { $issue } in { $repo }
github-issue-closed = { $user } closed the issue { $issue } in { $repo }
github-issue-closed-not_planned = { $user } closed the issue { $issue } in { $repo } as not planned
github-issue-closed-duplicate = { $user } closed the issue { $issue } in { $repo } as a duplicate
github-issue-reopened = { $user } reopened the issue { $issue } in { $repo }
github-issue-edited = { $user } edited the issue { $issue } in { $repo }
github-issue-deleted = { $user } deleted the issue { $issue } in { $repo }
github-issue-view = View issue

github-release-published = { $user } published the release { $release } in { $repo }
github-release-prereleased = { $user } published the pre-release { $release } in { $repo }
github-release-created = { $user } created the release { $release } in { $repo }
github-release-edited = { $user } edited the release { $release } in { $repo }
github-release-deleted = { $user } deleted the release { $release } in { $repo }
github-release-view = View release
