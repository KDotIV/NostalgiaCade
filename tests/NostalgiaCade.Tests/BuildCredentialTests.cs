using System.Diagnostics;
using NostalgiaCade.Client;
using Xunit;

namespace NostalgiaCade.Tests;

public class BuildCredentialTests
{
    [Theory]
    [InlineData("AZURE_DEVOPS_EXT_PAT")]
    [InlineData("azure_devops_ext_pat")]
    [InlineData("SYSTEM_ACCESSTOKEN")]
    [InlineData("System_AccessToken")]
    public void RemovesFeedCredentialsWithoutRemovingOperatorEnrollment(string credentialName)
    {
        var start = new ProcessStartInfo("ncade.exe") { UseShellExecute = false };
        start.Environment.Clear();
        start.Environment[credentialName] = "synthetic-build-token";
        start.Environment["NCADE_CATALOG_API_TOKEN"] = "synthetic-operator-token";
        start.Environment["NCADE_DATA_DIR"] = "isolated-cabinet";
        start.Environment["PATH"] = "tool-path";

        BuildCredentials.RemoveFrom(start);

        Assert.False(start.Environment.ContainsKey(credentialName));
        Assert.Equal("synthetic-operator-token", start.Environment["NCADE_CATALOG_API_TOKEN"]);
        Assert.Equal("isolated-cabinet", start.Environment["NCADE_DATA_DIR"]);
        Assert.Equal("tool-path", start.Environment["PATH"]);
    }
}
