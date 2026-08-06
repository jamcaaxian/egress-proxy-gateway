import { Navigate, Route, Routes } from "react-router-dom";
import EmployeePage from "@/pages/EmployeePage";
import AdminLoginPage from "@/pages/admin/AdminLoginPage";
import AdminLayout from "@/pages/admin/AdminLayout";
import DashboardPage from "@/pages/admin/DashboardPage";
import SubscriptionsPage from "@/pages/admin/SubscriptionsPage";
import NodesPage from "@/pages/admin/NodesPage";
import ConnectionsPage from "@/pages/admin/ConnectionsPage";
import RulesPage from "@/pages/admin/RulesPage";
import SettingsPage from "@/pages/admin/SettingsPage";
import LogsPage from "@/pages/admin/LogsPage";
import AdminsPage from "@/pages/admin/AdminsPage";

export default function App() {
    return (
        <Routes>
            <Route path="/" element={<EmployeePage />} />
            <Route path="/admin/login" element={<AdminLoginPage />} />
            <Route path="/admin" element={<AdminLayout />}>
                <Route index element={<Navigate to="dashboard" replace />} />
                <Route path="dashboard" element={<DashboardPage />} />
                <Route path="subscriptions" element={<SubscriptionsPage />} />
                <Route path="nodes" element={<NodesPage />} />
                <Route path="connections" element={<ConnectionsPage />} />
                <Route path="rules" element={<RulesPage />} />
                <Route path="settings" element={<SettingsPage />} />
                <Route path="logs" element={<LogsPage />} />
                <Route path="admins" element={<AdminsPage />} />
            </Route>
            <Route path="*" element={<Navigate to="/" replace />} />
        </Routes>
    );
}
