import { useState, useEffect } from "react";
import { useParams } from "react-router-dom";
import type { DashboardStats, SystemStats, ChartData } from "@/types";
import { MetricsChart } from "@/components/MetricsChart";
import Panel from "@/components/Panel";
import Stats from "@/components/Stats";
import { Skeleton } from "@/components/ui/skeleton";
import { formatDuration } from "@/lib/humanize";

export default function Metrics() {
  const { team } = useParams<{ team: string }>();
  const [statsLoading, setStatsLoading] = useState(true);
  const [serverStartTime, setServerStartTime] = useState<string | null>(null);
  const [uptimeDisplay, setUptimeDisplay] = useState("...");

  const [dashboardStats, setDashboardStats] = useState<DashboardStats>({
    activeConnections: 0,
    totalUsers: 0,
  });

  const [systemStats, setSystemStats] = useState<SystemStats>({
    memoryUsedMB: 0,
    memoryTotalMB: 0,
    systemMemoryUsedGB: 0,
    systemMemoryTotalGB: 0,
    systemMemoryUsagePercent: 0,
    cpuUsagePercent: 0,
    numCpu: 0,
    goroutines: 0,
    hostname: "",
    os: "",
    architecture: "",
  });

  const [chartData, setChartData] = useState<ChartData>({
    memory_usage: [],
    cpu_usage: [],
  });

  const getDashboardStats = async (showLoading = true) => {
    if (!team) return;
    if (showLoading) {
      setStatsLoading(true);
    }
    try {
      const res = await fetch("/api/v1/config/stats", {
        headers: {
          "x-team-slug": team,
        },
      });

      if (res.ok) {
        const data = await res.json();
        const teamStats = data.team_stats;
        const sysStats = data.system_stats;

        setDashboardStats({
          activeConnections: teamStats.active_connections,
          totalUsers: teamStats.team_members,
        });

        setSystemStats({
          memoryUsedMB: sysStats.memory_used_mb || 0,
          memoryTotalMB: sysStats.memory_total_mb || 0,
          systemMemoryUsedGB: sysStats.system_memory_used_gb || 0,
          systemMemoryTotalGB: sysStats.system_memory_total_gb || 0,
          systemMemoryUsagePercent: sysStats.system_memory_usage_percent || 0,
          cpuUsagePercent: sysStats.cpu_usage_percent || 0,
          numCpu: sysStats.num_cpu || 0,
          goroutines: sysStats.goroutines || 0,
          hostname: sysStats.hostname || "",
          os: sysStats.os || "",
          architecture: sysStats.architecture || "",
        });

        // Set chart data if available
        if (data.chart_data) {
          setChartData({
            memory_usage: data.chart_data.memory_usage || [],
            cpu_usage: data.chart_data.cpu_usage || [],
            latest: data.chart_data.latest,
          });
        }

        if (sysStats?.server_start_time) {
          setServerStartTime(sysStats.server_start_time);
        }
      }
    } catch (error) {
      console.error("Failed to fetch stats:", error);
      if (showLoading) {
        setDashboardStats({
          activeConnections: 0,
          totalUsers: 0,
        });
        setSystemStats({
          memoryUsedMB: 0,
          memoryTotalMB: 0,
          systemMemoryUsedGB: 0,
          systemMemoryTotalGB: 0,
          systemMemoryUsagePercent: 0,
          cpuUsagePercent: 0,
          numCpu: 0,
          goroutines: 0,
          hostname: "",
          os: "",
          architecture: "",
        });
        setChartData({
          memory_usage: [],
          cpu_usage: [],
        });
        setUptimeDisplay("Unknown");
      }
    } finally {
      if (showLoading) {
        setStatsLoading(false);
      }
    }
  };

  useEffect(() => {
    getDashboardStats(true);

    // Set up polling interval to refresh stats every 5 seconds
    const statsPollingInterval = setInterval(() => {
      getDashboardStats(false);
    }, 5000);

    return () => clearInterval(statsPollingInterval);
  }, [team]);

  // Ticks the uptime once a second. Keyed on serverStartTime so the interval is
  // rebuilt when it arrives — previously the effect only depended on `team`, so
  // the tick closed over a null start time and the display never advanced.
  useEffect(() => {
    if (!serverStartTime) return;

    const start = new Date(serverStartTime).getTime();
    const tick = () => setUptimeDisplay(formatDuration(Date.now() - start));

    tick();
    const uptimeInterval = setInterval(tick, 1000);
    return () => clearInterval(uptimeInterval);
  }, [serverStartTime]);

  const readouts = [
    {
      label: "Active tunnels",
      value: dashboardStats.activeConnections.toString(),
    },
    {
      label: "Team members",
      value: dashboardStats.totalUsers.toString(),
    },
    { label: "Server uptime", value: uptimeDisplay },
  ];

  const systemInfo = [
    { label: "Hostname", value: systemStats.hostname || "unknown" },
    { label: "Operating system", value: systemStats.os || "unknown" },
    { label: "Architecture", value: systemStats.architecture || "unknown" },
    { label: "CPU cores", value: `${systemStats.numCpu}` },
    { label: "CPU usage", value: `${systemStats.cpuUsagePercent.toFixed(2)}%` },
    {
      label: "System memory",
      value: `${systemStats.systemMemoryTotalGB.toFixed(2)} GB`,
    },
    {
      label: "App memory in use",
      value: `${systemStats.memoryUsedMB.toFixed(1)} MB`,
    },
    {
      label: "App memory pool",
      value: `${systemStats.memoryTotalMB.toFixed(1)} MB`,
    },
    { label: "Goroutines", value: systemStats.goroutines.toLocaleString() },
  ];

  return (
    <div className="space-y-6">
      <Stats
        items={readouts.map(({ label, value }) => ({
          label,
          value: statsLoading ? <Skeleton className="h-8 w-24" /> : value,
        }))}
      />

      <MetricsChart chartData={chartData} isLoading={statsLoading} />

      <Panel
        title="System information"
        description="Hardware and runtime details for the machine running Portr."
        flush
      >
        <dl className="grid gap-x-8 gap-y-0 px-5 py-2 sm:grid-cols-2 lg:grid-cols-3">
          {systemInfo.map(({ label, value }) => (
            <div
              key={label}
              className="flex items-baseline justify-between gap-4 border-b py-2.5 text-sm"
            >
              <dt className="text-muted-foreground">{label}</dt>
              <dd className="min-w-0 truncate font-medium tabular-nums">
                {statsLoading ? (
                  <Skeleton className="h-3.5 w-16" />
                ) : (
                  value
                )}
              </dd>
            </div>
          ))}
        </dl>
      </Panel>
    </div>
  );
}
