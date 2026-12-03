import {
  Routes,
  Route,
  Navigate,
  Outlet,
  useSearchParams,
} from "react-router-dom";
import { RequireAuth } from "./components/RequireAuth";
import { RequireSignedOut } from "./components/RequireSignedOut";
import { PublicLayout } from "./components/PublicLayout";
import { LandingPage } from "./pages/Landing";
import { AboutPage } from "./pages/company/About";
import { ContactPage } from "./pages/company/Contact";
import { TermsPage } from "./pages/legal/Terms";
import { PrivacyPage } from "./pages/legal/Privacy";
import { Signup } from "./pages/auth/Signup";
import { Login } from "./pages/auth/Login";
import { BuyerLogin } from "./pages/account/BuyerLogin";
import { BuyerSignup } from "./pages/account/BuyerSignup";
import { AccountHome } from "./pages/account/AccountHome";
import { PlatformLogin } from "./pages/platform/PlatformLogin";
import { PlatformDashboard } from "./pages/platform/PlatformDashboard";
import { StoreFinderPage } from "./pages/store/StoreFinder";
import { StallProfilePage } from "./pages/admin/StallProfile";
import { ProductsPage } from "./pages/admin/Products";
import { NewProductPage } from "./pages/admin/NewProduct";
import { OrdersPage } from "./pages/admin/Orders";
import { NotifyPage } from "./pages/admin/Notify";
import { ReplyPage } from "./pages/admin/Reply";
import { ReplyMetricsPage } from "./pages/admin/ReplyMetrics";
import { TicketDetailPage } from "./pages/admin/TicketDetail";
import { HireMePage } from "./pages/admin/HireMe";
import { ManufacturingPage } from "./pages/admin/Manufacturing";
import { AIFeaturesPage } from "./pages/admin/AIFeatures";
import { BookingConversationPage } from "./pages/admin/BookingConversation";
import { CreatorProfilePage } from "./pages/store/CreatorProfile";
import { StorefrontPage } from "./pages/store/Storefront";
import { ProductDetailPage } from "./pages/store/ProductDetail";
import { CartPage } from "./pages/store/Cart";
import { OrderSuccessPage } from "./pages/store/OrderSuccess";
import { OrderTrackingPage } from "./pages/store/OrderTracking";

function LegacyStorefrontRedirect() {
  const [params] = useSearchParams();
  const subdomain = params.get("store")?.trim();

  return subdomain ? (
    <Navigate to={`/store/${encodeURIComponent(subdomain)}`} replace />
  ) : (
    <Navigate to="/stores" replace />
  );
}

function App() {
  return (
    <Routes>

      <Route element={<PublicLayout />}>
        <Route path="/" element={<LandingPage />} />
        <Route path="/about" element={<AboutPage />} />
        <Route path="/contact" element={<ContactPage />} />
        <Route path="/terms" element={<TermsPage />} />
        <Route path="/privacy" element={<PrivacyPage />} />
        <Route path="/stores" element={<StoreFinderPage />} />
        <Route path="/order/track" element={<OrderTrackingPage />} />


        <Route
          path="/account"
          element={
            <RequireAuth scope="buyer">
              <AccountHome />
            </RequireAuth>
          }
        />
      </Route>

      <Route
        element={
          <RequireSignedOut scope="tenant">
            <Outlet />
          </RequireSignedOut>
        }
      >
        <Route path="/signup" element={<Signup />} />
        <Route path="/login" element={<Login />} />
      </Route>


      <Route
        element={
          <RequireSignedOut scope="buyer">
            <Outlet />
          </RequireSignedOut>
        }
      >
        <Route path="/account/login" element={<BuyerLogin />} />
        <Route path="/account/signup" element={<BuyerSignup />} />
      </Route>



      <Route
        path="/platform/login"
        element={
          <RequireSignedOut scope="admin">
            <PlatformLogin />
          </RequireSignedOut>
        }
      />
      <Route
        path="/platform"
        element={
          <RequireAuth scope="admin">
            <PlatformDashboard />
          </RequireAuth>
        }
      />


      <Route
        element={
          <RequireAuth scope="tenant">
            <Outlet />
          </RequireAuth>
        }
      >
        <Route path="/admin/stall" element={<StallProfilePage />} />
        <Route path="/admin/products" element={<ProductsPage />} />
        <Route path="/admin/products/new" element={<NewProductPage />} />

        <Route
          path="/admin/products/:id"
          element={<Navigate to="/admin/products" replace />}
        />
        <Route path="/admin/orders" element={<OrdersPage />} />
        <Route path="/admin/notify" element={<NotifyPage />} />
        <Route path="/admin/reply" element={<ReplyPage />} />

        <Route path="/admin/reply/metrics" element={<ReplyMetricsPage />} />
        <Route path="/admin/reply/:id" element={<TicketDetailPage />} />
        <Route path="/admin/hire" element={<HireMePage />} />
        <Route path="/admin/manufacturing" element={<ManufacturingPage />} />
        <Route path="/admin/ai" element={<AIFeaturesPage />} />

        <Route
          path="/admin/hire/onboarding"
          element={<Navigate to="/admin/hire" replace />}
        />
        <Route
          path="/admin/hire/bookings/:id"
          element={<BookingConversationPage />}
        />
      </Route>


      <Route path="/store" element={<LegacyStorefrontRedirect />} />
      <Route path="/store/:subdomain" element={<StorefrontPage />} />
      <Route
        path="/store/:subdomain/products/:slug"
        element={<ProductDetailPage />}
      />
      <Route path="/store/:subdomain/hire" element={<CreatorProfilePage />} />
      <Route path="/cart" element={<CartPage />} />
      <Route path="/order/success" element={<OrderSuccessPage />} />


      <Route path="*" element={<Navigate to="/" replace />} />
    </Routes>
  );
}

export default App;
