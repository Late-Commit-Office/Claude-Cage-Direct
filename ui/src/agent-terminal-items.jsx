import React, { useEffect, useState } from "react";
import { AgentIcon } from "./agent-icon";
import { api } from "./api";

// One menu item per signed-in account of another vendor's agent CLI. Shows
// nothing while loading, on failure or without accounts, so the menu then
// looks as it does upstream. The labels are product and account names.
export function AgentTerminalItems({ disabled, onSelect }) {
  const [accounts, setAccounts] = useState([]);
  useEffect(() => {
    const request = new AbortController();
    api("/agent-accounts", undefined, undefined, {}, { signal: request.signal })
      .then(found => { if (!request.signal.aborted && Array.isArray(found)) setAccounts(found); })
      .catch(() => {});
    return () => request.abort();
  }, []);
  return accounts.map(({ id, provider_name: provider, label }) =>
    <button key={id} role="menuitem" disabled={disabled} onClick={() => onSelect(id)}>
      <AgentIcon />{provider} · {label}
    </button>);
}
