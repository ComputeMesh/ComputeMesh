<#-- "example-labs-gmbh" is written "Example Labs GmbH", as everywhere else. -->
<#assign forms = {"gmbh":"GmbH","mbh":"mbH","ag":"AG","se":"SE","kg":"KG","kgaa":"KGaA","ug":"UG","ohg":"OHG","gbr":"GbR","ltd":"Ltd","llc":"LLC","plc":"PLC","bv":"BV","nv":"NV","sa":"SA","sas":"SAS","srl":"SRL","spa":"SpA","ab":"AB","oy":"Oy"}>
<#assign short = {"ai":"AI","it":"IT","gpu":"GPU","hpc":"HPC","eu":"EU"}>
<#assign slug = (user.attributes.company)!"">
<#assign company = slug>
<#if slug?matches("[a-z0-9]+(-[a-z0-9]+)*")>
<#assign company = "">
<#list slug?split("-") as w><#assign company = company + (w?index gt 0)?then(" ", "") + ((w?index gt 0 && w?index gte slug?split("-")?size - 2)?then(forms[w]!"", "")?has_content)?then(forms[w]!"", short[w]!((w?index gt 0 && (w == "and" || w == "of"))?then(w, w?cap_first)))></#list>
</#if>
Hello<#if (user.firstName)?has_content> ${user.firstName}</#if>,

You're invited<#if company?has_content> to join ${company}</#if> on ComputeMesh, where companies share computers and run work on each other's hardware.

Set your password to get started:
${link}

You sign in with ${(user.email)!""}. The link works once and expires in ${linkExpirationFormatter(linkExpiration)}.

If you did not expect this, ignore this email.
