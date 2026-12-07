using System.Diagnostics;

namespace NostalgiaCade.Client;

/// <summary>Feed credentials belong to the build process, never a running cabinet.</summary>
public static class BuildCredentials
{
    public static void RemoveFrom(ProcessStartInfo start)
    {
        foreach (var name in start.Environment.Keys.ToArray())
            if (name.Equals("AZURE_DEVOPS_EXT_PAT", StringComparison.OrdinalIgnoreCase)
                || name.Equals("SYSTEM_ACCESSTOKEN", StringComparison.OrdinalIgnoreCase))
                start.Environment.Remove(name);
    }
}
