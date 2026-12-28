<#assign company = (user.attributes.company)!"">
Hello ${(user.firstName)!""},

You're invited<#if company?has_content> to join ${company}</#if> on ComputeMesh, where companies share computers and run work on each other's hardware.

Set your password to get started:
${link}

You sign in with ${(user.email)!""}. The link works once and expires in ${linkExpirationFormatter(linkExpiration)}.

If you did not expect this, ignore this email.
