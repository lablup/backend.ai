// Package containerregistryservice is the registryclient.Client over HTTP: it reads the images of a
// container registry, asks which namespaces a login reaches, reads and sets the storage quota
// of a Harbor project and deletes a tag. It is the service layer of the calls to a registry,
// the system outside the database. It imports internal/domain and the standard library and
// reaches no database.
//
//   - ScanPage reads one page of repositories with all their tags, or one `<repository>:<tag>`,
//     through the API v2 of the registry (tag list, manifest, config blob). A manifest list or
//     an index gives one image for each platform; the architecture of a single manifest is the
//     one of its config blob, or of its tag name when the config names none. A refused login
//     and a setting that makes the call impossible are a registryclient.Stop; a tag that fails
//     is counted in Failed. A call reads within Options.PageLimit. The Next cursor is
//     `<list cursor>#<index>` when the limit stops it inside a page, and the next call
//     continues from that repository; the starting repository of a call that does not finish
//     in time is counted in Failed and skipped. Reach, quota and tag delete end within
//     Options.CallLimit.
//   - The ENTRYPOINT and the CMD of an image are those of `config` in its config blob (not of
//     `container_config`). One the image does not have is empty. One that cannot be
//     kept is nil and the image is still read: not a list of strings (a null element included),
//     text that is not valid UTF-8, a NUL character or longer than 64 KiB.
//   - The repositories come from the catalog (docker, ocp), the Harbor API (harbor, harbor2),
//     the GitHub packages API (github), the GitLab registry API (gitlab, with the
//     `api_endpoint` of the server settings) or DescribeRepositories signed with the AWS
//     signature version 4 (ecr, ecr-public). The type local reads the Docker daemon of the
//     host and has no client.
//   - Reach lists the namespaces the credential reaches: the projects, the owner and the
//     organizations, the projects of the member, the first path segments of the repositories.
//     The list is also the check of the login: a refusal is the result false. A list longer
//     than the pages the call reads, and a registry with no catalog, are an error.
//   - Quota, SetQuota, DeleteQuota and DeleteTag call the Harbor API v2.0 (harbor2).
//   - ECR signs by hand with the AWS signature version 4 (no AWS SDK); the region is a name of
//     lower case letters, digits and hyphens. A redirect from https to http and a login sent
//     to an http token service are rejected.
//   - The credential is read from registryclient.Target. A secret goes to the registry and
//     into no log line, error or answer.
package containerregistryservice
