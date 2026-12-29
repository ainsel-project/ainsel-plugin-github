// Package tooldesc holds the one description each of the plugin's MCP tools
// carries, read by the MCP endpoint when it answers tools/list.
//
// The keys are the tools' bare names, exactly as the manifest's mcp.audience
// spells them. A name the table does not hold answers as the empty string.
package tooldesc

// descriptions maps each bare tool name to the sentence tools/list carries.
var descriptions = map[string]string{
	"list_work":           "List the work AInsel agents did on GitHub: the issues and pull requests they ran on, each with its runs, cost, and page on GitHub, newest activity first.",
	"get_work_item":       "Read one GitHub issue or pull request: the runs that worked on it, what they cost, and its page on GitHub.",
	"list_now":            "List the runs that are still going in the observed groups — queued and running — with the thread each works on, the pages to read it at, and the reason when nothing is running because no group is observed yet.",
	"get_invocation_work": "Read one invocation's work: the thread the run belongs to, its runs, and what the runs around it have cost — null when any of them was never priced. Not found when the run belongs to no observed agent.",
	"observe_get":         "Read the AInsel groups this plugin observes: the stored names, and a warning for each name no agent is visible in for the caller.",
	"observe_update":      "Replace the list of AInsel groups this plugin observes. The save is the whole list — an omitted group stops being observed. Admin-only; unknown names are stored and answered with warnings naming the groups no agent is visible in.",
}

// Description returns the tool's description, or "" for a name the table does
// not hold.
func Description(name string) string {
	return descriptions[name]
}
